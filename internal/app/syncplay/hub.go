package syncplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/syncplay"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

type connEntry struct {
	sender   syncplay.MessageSender
	username string
}

// defaultMaxRoomsPerHost caps how many rooms one user may host at once. The
// janitor bounds growth in TIME (empty rooms age out), but a scripted create
// loop could still spike the table between sweeps - this is the per-user
// backstop. Generous on purpose: a legitimate host juggling a few watch
// parties must never hit it, so it is a safety limit, not a tuning knob (no
// operator-facing config surface, per the project's env-config rule).
const defaultMaxRoomsPerHost = 20

// ErrTooManyRooms is returned when a user is already at the per-host room cap.
var ErrTooManyRooms = errors.New("syncplay: too many active rooms for this user")

// GuestTokenRevoker withdraws the streaming tokens a room's join code minted.
// A guest token carries no user, so it is unreachable by every other revocation
// path in the product - the room dying is the only event that can take it back.
type GuestTokenRevoker interface {
	RevokeByRoom(roomID string) int
}

type Hub struct {
	repo            syncplay.RoomRepository
	maxRoomsPerHost int
	guestTokens     GuestTokenRevoker
	mu              sync.RWMutex
	conns           map[string]map[string]*connEntry // roomID → userID → entry (latest sender)
	connCounts      map[string]map[string]int        // roomID → userID → active connection count
	// emptyGrace is how long a room with no live socket is kept before it is
	// deleted. A host who leaves the app to send the code, or whose phone
	// drops the socket in the background, comes back to the same room.
	emptyGrace  time.Duration
	emptyTimers map[string]*time.Timer // roomID → pending deletion of the emptied room
}

type HubOption func(*Hub)

// WithGuestTokenRevoker ties the room lifetime to the guest tokens its code
// handed out. Optional: a Hub without one still works, it just cannot revoke.
func WithGuestTokenRevoker(r GuestTokenRevoker) HubOption {
	return func(h *Hub) { h.guestTokens = r }
}

// defaultEmptyRoomGrace keeps an emptied room long enough for its host to come
// back from sharing the code or from a dropped connection.
const defaultEmptyRoomGrace = 15 * time.Minute

// WithEmptyRoomGrace sets how long a room left with no live socket survives.
// Zero or less deletes it with its last socket.
func WithEmptyRoomGrace(d time.Duration) HubOption {
	return func(h *Hub) { h.emptyGrace = d }
}

func NewHub(repo syncplay.RoomRepository, opts ...HubOption) *Hub {
	h := &Hub{
		repo:            repo,
		maxRoomsPerHost: defaultMaxRoomsPerHost,
		conns:           make(map[string]map[string]*connEntry),
		connCounts:      make(map[string]map[string]int),
		emptyGrace:      defaultEmptyRoomGrace,
		emptyTimers:     make(map[string]*time.Timer),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// revokeGuestTokens is called on every path that actually deletes a room, so
// "the room is gone" and "its guest tokens are gone" cannot drift apart.
func (h *Hub) revokeGuestTokens(ctx context.Context, roomID string) {
	if h.guestTokens == nil || roomID == "" {
		return
	}
	if n := h.guestTokens.RevokeByRoom(roomID); n > 0 {
		slog.InfoContext(ctx, "syncplay: revoked guest tokens with their room",
			slog.String("room_id", roomID), slog.Int("count", n))
	}
}

// checkRoomQuota refuses room creation once the host is at the cap. Called at
// the head of every CreateRoom* entry point. A count-then-create race can let
// a burst of concurrent creates slip a couple over the ceiling; that is
// acceptable for a backstop whose purpose is bounding a scripted loop, not
// exact accounting.
func (h *Hub) checkRoomQuota(ctx context.Context, hostID string) error {
	if h.maxRoomsPerHost <= 0 {
		return nil
	}
	n, err := h.repo.CountActiveByHost(ctx, hostID)
	if err != nil {
		return fmt.Errorf("count host rooms: %w", err)
	}
	if n >= h.maxRoomsPerHost {
		return ErrTooManyRooms
	}
	return nil
}

// ForgetMembers empties the rooms a previous run left with members. To be
// called before the server accepts its first socket.
func (h *Hub) ForgetMembers(ctx context.Context) {
	if err := h.repo.ForgetMembers(ctx); err != nil {
		slog.WarnContext(ctx, "syncplay: members of the previous run not cleared", slog.Any("err", err))
	}
}

// StartJanitor sweeps stale empty rooms every interval until ctx is cancelled,
// deleting rooms that have had no member for maxAge (a room created via REST
// whose host never opened the ws would otherwise leak). The age of a room
// emptied by a disconnect counts from that disconnect, so maxAge, longer than
// the grace, never cuts it short, even after a restart lost the grace timer. It runs one sweep
// immediately, then on each tick. Blocking - run it in its own goroutine.
func (h *Hub) StartJanitor(ctx context.Context, interval, maxAge time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ids, err := h.repo.DeleteStaleEmptyRooms(ctx, time.Now().Add(-maxAge)); err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "syncplay janitor: sweep failed", slog.Any("err", err))
			}
		} else if len(ids) > 0 {
			slog.InfoContext(ctx, "syncplay janitor: swept stale rooms", slog.Int("count", len(ids)))
			// A swept room may have minted guest tokens before anyone joined it.
			for _, id := range ids {
				h.revokeGuestTokens(ctx, id)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Hub) CreateRoom(ctx context.Context, hostID, mediaID, name string) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.CreateRoom")
	defer span.End()
	return h.CreateRoomTyped(ctx, hostID, mediaID, name, "video")
}

func (h *Hub) CreateRoomTyped(ctx context.Context, hostID, mediaID, name, mediaType string) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.CreateRoomTyped")
	defer span.End()
	if err := h.checkRoomQuota(ctx, hostID); err != nil {
		return nil, err
	}
	code, err := syncplay.GenerateCode()
	if err != nil {
		return nil, fmt.Errorf("generate room code: %w", err)
	}
	if mediaType == "" {
		mediaType = "video"
	}
	room, err := syncplay.NewRoom(id.New("room-"), code, name, shared.UserID(hostID), shared.MediaItemID(mediaID), mediaType)
	if err != nil {
		return nil, fmt.Errorf("build room: %w", err)
	}
	if err := h.repo.Create(ctx, room); err != nil {
		return nil, fmt.Errorf("create room: %w", err)
	}
	return room, nil
}

// CreateRoomFromPlaylist creates a music room with a queue of track IDs from a playlist.
// The first track becomes the current MediaID; track_index starts at 0.
// trackIDs must be non-empty.
func (h *Hub) CreateRoomFromPlaylist(ctx context.Context, hostID, playlistID, name string, trackIDs []string) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.CreateRoomFromPlaylist")
	defer span.End()
	if len(trackIDs) == 0 {
		return nil, fmt.Errorf("playlist has no tracks")
	}
	if err := h.checkRoomQuota(ctx, hostID); err != nil {
		return nil, err
	}
	code, err := syncplay.GenerateCode()
	if err != nil {
		return nil, fmt.Errorf("generate room code: %w", err)
	}
	queue := make([]shared.MediaItemID, 0, len(trackIDs))
	for _, t := range trackIDs {
		queue = append(queue, shared.MediaItemID(t))
	}
	room, err := syncplay.NewRoom(id.New("room-"), code, name, shared.UserID(hostID), shared.MediaItemID(trackIDs[0]), "music")
	if err != nil {
		return nil, fmt.Errorf("build room: %w", err)
	}
	plID := playlistID
	room.PlaylistID = &plID
	room.Queue = queue
	if err := h.repo.Create(ctx, room); err != nil {
		return nil, fmt.Errorf("create room: %w", err)
	}
	return room, nil
}

// CreateRoomFromQueue creates a music room from an explicit ordered list of
// track IDs (a mix of albums, individual tracks and playlists assembled by the
// client). The first track becomes the current MediaID; track_index starts at
// 0. trackIDs must be non-empty. Unlike CreateRoomFromPlaylist the room is not
// bound to a source playlist.
func (h *Hub) CreateRoomFromQueue(ctx context.Context, hostID, name string, trackIDs []string) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.CreateRoomFromQueue")
	defer span.End()
	if len(trackIDs) == 0 {
		return nil, fmt.Errorf("queue has no tracks")
	}
	if err := h.checkRoomQuota(ctx, hostID); err != nil {
		return nil, err
	}
	code, err := syncplay.GenerateCode()
	if err != nil {
		return nil, fmt.Errorf("generate room code: %w", err)
	}
	queue := make([]shared.MediaItemID, 0, len(trackIDs))
	for _, t := range trackIDs {
		queue = append(queue, shared.MediaItemID(t))
	}
	room, err := syncplay.NewRoom(id.New("room-"), code, name, shared.UserID(hostID), shared.MediaItemID(trackIDs[0]), "music")
	if err != nil {
		return nil, fmt.Errorf("build room: %w", err)
	}
	room.Queue = queue
	if err := h.repo.Create(ctx, room); err != nil {
		return nil, fmt.Errorf("create room: %w", err)
	}
	return room, nil
}

func (h *Hub) GetRoom(ctx context.Context, roomID string) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.GetRoom")
	defer span.End()
	return h.repo.Get(ctx, roomID)
}

// GetRoomByCode normalizes here rather than at each entry point: the code is
// typed by a guest on a phone, a television remote or a paste, and the lookup
// is an exact match in SQL.
func (h *Hub) GetRoomByCode(ctx context.Context, code string) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.GetRoomByCode")
	defer span.End()
	return h.repo.GetByCode(ctx, syncplay.NormalizeCode(code))
}

func (h *Hub) JoinRoom(ctx context.Context, roomID, userID, username string) error {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.JoinRoom")
	defer span.End()
	member := syncplay.Member{
		UserID:   shared.UserID(userID),
		Username: username,
		JoinedAt: time.Now().UTC(),
	}
	if err := h.repo.AddMember(ctx, roomID, member); err != nil {
		return fmt.Errorf("join room: %w", err)
	}
	return nil
}

func (h *Hub) LeaveRoom(ctx context.Context, roomID, userID string) error {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.LeaveRoom")
	defer span.End()
	deleted, _, err := h.repo.RemoveMemberAndDeleteIfEmpty(ctx, roomID, userID)
	if err != nil {
		return fmt.Errorf("leave room: %w", err)
	}
	if deleted {
		h.revokeGuestTokens(ctx, roomID)
	}
	return nil
}

// ConnectMember registers a WebSocket sender, adds the member to the room,
// sends the current state to the new member, and broadcasts member_joined.
func (h *Hub) ConnectMember(ctx context.Context, roomID, userID, username string, sender syncplay.MessageSender) (*syncplay.Room, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.ConnectMember")
	defer span.End()
	if err := h.repo.AddMember(ctx, roomID, syncplay.Member{
		UserID:   shared.UserID(userID),
		Username: username,
		JoinedAt: time.Now().UTC(),
	}); err != nil {
		return nil, err
	}

	h.mu.Lock()
	if h.conns[roomID] == nil {
		h.conns[roomID] = make(map[string]*connEntry)
	}
	if h.connCounts[roomID] == nil {
		h.connCounts[roomID] = make(map[string]int)
	}
	h.conns[roomID][userID] = &connEntry{sender: sender, username: username}
	h.connCounts[roomID][userID]++
	h.mu.Unlock()

	room, err := h.repo.Get(ctx, roomID)
	if err != nil {
		// Get failed *after* we registered the connection and added the room
		// member. Roll both back: the ws handler returns before arming its
		// defer DisconnectMember, so without this the dead connection lingers
		// in h.conns forever (every future broadcast retries a send to it) and
		// the room keeps a phantom member.
		h.mu.Lock()
		if m := h.conns[roomID]; m != nil {
			delete(m, userID)
			if len(m) == 0 {
				delete(h.conns, roomID)
			}
		}
		if c := h.connCounts[roomID]; c != nil {
			c[userID]--
			if c[userID] <= 0 {
				delete(c, userID)
			}
			if len(c) == 0 {
				delete(h.connCounts, roomID)
			}
		}
		h.mu.Unlock()
		if rmErr := h.repo.RemoveMember(ctx, roomID, userID); rmErr != nil {
			slog.WarnContext(ctx, "syncplay: rollback RemoveMember after Get failure",
				slog.String("roomID", roomID), slog.String("userID", userID), slog.Any("err", rmErr))
		}
		return nil, err
	}

	// The host back within the grace: the room is theirs again and nothing is
	// pending. A guest arriving meanwhile leaves the timer running: if the host
	// stays away for the whole grace, the room elects among those present.
	if string(room.HostID) == userID {
		h.mu.Lock()
		if t := h.emptyTimers[roomID]; t != nil {
			t.Stop()
			delete(h.emptyTimers, roomID)
		}
		h.mu.Unlock()
	}

	stateMsg := liveStateOf(room)
	if data, mErr := json.Marshal(stateMsg); mErr == nil {
		if err := sender.SendMessage(data); err != nil {
			slog.WarnContext(ctx, "send initial state failed", slog.String("roomID", roomID), slog.String("userID", userID), slog.Any("err", err))
		}
	}

	// Who hosts, said to the arrival itself: an election is announced once, to
	// those connected then. A host coming back within the grace, or a former
	// one reconnecting after an election, would otherwise guess.
	if data, mErr := json.Marshal(syncplay.SyncCommand{Type: "host_changed", UserID: string(room.HostID), RoomID: roomID}); mErr == nil {
		if err := sender.SendMessage(data); err != nil {
			slog.WarnContext(ctx, "send current host failed", slog.String("roomID", roomID), slog.String("userID", userID), slog.Any("err", err))
		}
	}

	joinMsg := syncplay.SyncCommand{
		Type:     "member_joined",
		UserID:   userID,
		Username: syncplay.MaskUsername(username),
		RoomID:   roomID,
	}
	h.broadcast(roomID, userID, joinMsg)

	return room, nil
}

// DisconnectMember removes the sender and broadcasts member_left.
// Bug #3: only the last connection for a user triggers member removal; while a
// second tab is open the member record stays and no member_left is emitted.
// Bug #2: host election is delegated to RemoveMemberAndDeleteIfEmpty, which
// performs it atomically under the repo lock so a concurrent disconnect cannot
// elect a member who has already departed.
func (h *Hub) DisconnectMember(ctx context.Context, roomID, userID string) error {
	// The disconnect is what cancels the websocket's request context, so the
	// cleanup must outlive it: with it, the member was never removed, an empty
	// room never deleted and no host elected ("context canceled", dev log
	// 2026-09-24).
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.DisconnectMember")
	defer span.End()

	h.mu.Lock()
	var activeConns int
	roomIdle := false
	if c := h.connCounts[roomID]; c != nil {
		c[userID]--
		activeConns = c[userID]
		if activeConns <= 0 {
			delete(c, userID)
			if m := h.conns[roomID]; m != nil {
				delete(m, userID)
				if len(m) == 0 {
					delete(h.conns, roomID)
				}
			}
			if len(c) == 0 {
				delete(h.connCounts, roomID)
				roomIdle = true
			}
		}
	}
	h.mu.Unlock()

	if activeConns > 0 {
		// User still has other active connections in this room; member record
		// stays and no member_left is broadcast to avoid false departures.
		return nil
	}

	leaveMsg := syncplay.SyncCommand{
		Type:   "member_left",
		UserID: userID,
		RoomID: roomID,
	}
	h.broadcast(roomID, userID, leaveMsg)

	// The last live socket gone: the room is kept for the grace period, not
	// deleted with it. A silent or backgrounded host used to take the room
	// down with their socket, and the code the guest typed a minute later
	// answered "room not found". The member leaves now; the room goes once
	// the grace runs out with nobody back (scheduleEmptyRoomDelete).
	if roomIdle && h.emptyGrace > 0 {
		if err := h.repo.RemoveMember(ctx, roomID, userID); err != nil {
			return fmt.Errorf("disconnect member: %w", err)
		}
		// A reload reconnects in between: its ConnectMember added the member
		// before this removal ran, and must not come out of it a non-member.
		h.mu.RLock()
		back := h.connCounts[roomID][userID] > 0
		h.mu.RUnlock()
		if back {
			if err := h.repo.AddMember(ctx, roomID, syncplay.Member{UserID: shared.UserID(userID), JoinedAt: time.Now().UTC()}); err != nil {
				return fmt.Errorf("re-add reconnected member: %w", err)
			}
			return nil
		}
		h.scheduleEmptyRoomDelete(roomID)
		return nil
	}

	// Otherwise delete the room when this was the last member - a watch party
	// that ends by everyone closing their tab (the WS-close path, not the
	// LeaveRoom button) must not leak its syncplay_rooms row.
	// Host election (if needed) is performed atomically inside the repo call.
	deleted, newHostID, err := h.repo.RemoveMemberAndDeleteIfEmpty(ctx, roomID, userID)
	if err != nil {
		return fmt.Errorf("disconnect member: %w", err)
	}
	if deleted {
		h.revokeGuestTokens(ctx, roomID)
	}

	if newHostID != "" {
		h.broadcast(roomID, "", syncplay.SyncCommand{
			Type:   "host_changed",
			UserID: newHostID,
			RoomID: roomID,
		})
	}

	return nil
}

// scheduleEmptyRoomDelete settles a room whose last socket closed, once the
// grace has run out: deleted if nobody is connected, otherwise handed to a
// present member if the host is still away. The host coming back cancels it
// (ConnectMember). A restart loses the timer; the janitor then takes the room
// once it has been empty for its maxAge, counted from the last departure.
func (h *Hub) scheduleEmptyRoomDelete(roomID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if t := h.emptyTimers[roomID]; t != nil {
		t.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(h.emptyGrace, func() {
		h.mu.Lock()
		if h.emptyTimers[roomID] != timer {
			h.mu.Unlock()
			return
		}
		delete(h.emptyTimers, roomID)
		present := len(h.connCounts[roomID]) > 0
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if present {
			h.replaceAwayHost(ctx, roomID)
			return
		}
		// The check above is in memory and the lock is released: a host
		// reconnecting now adds itself as a member first, so the store keeps
		// a room that is no longer empty, and its guest tokens with it.
		deleted, err := h.repo.DeleteIfEmpty(ctx, roomID)
		if err != nil {
			slog.WarnContext(ctx, "syncplay: delete emptied room", slog.String("room_id", roomID), slog.Any("err", err))
			return
		}
		if deleted {
			h.revokeGuestTokens(ctx, roomID)
		}
	})
	h.emptyTimers[roomID] = timer
}

// replaceAwayHost hands the room to a present member when its host has no
// live socket: the host-only controls would otherwise belong to nobody.
func (h *Hub) replaceAwayHost(ctx context.Context, roomID string) {
	room, err := h.repo.Get(ctx, roomID)
	if err != nil || room == nil {
		return
	}
	host := string(room.HostID)
	h.mu.RLock()
	hostLive := h.connCounts[roomID][host] > 0
	h.mu.RUnlock()
	if hostLive {
		return
	}
	// The away host left the members when its last socket closed. The store
	// hands the room over only while that is still so: a host reconnecting
	// after the check above is a member again and keeps the room.
	newHostID, err := h.repo.HandOverFromAbsentHost(ctx, roomID)
	if err != nil {
		if !errors.Is(err, shared.ErrNotFound) {
			slog.WarnContext(ctx, "syncplay: replace away host", slog.String("room_id", roomID), slog.Any("err", err))
		}
		return
	}
	if newHostID != "" {
		h.broadcast(roomID, "", syncplay.SyncCommand{Type: "host_changed", UserID: newHostID, RoomID: roomID})
	}
}

// liveStateOf is the room's position RIGHT NOW, as a "state" message.
//
// The stored position is a snapshot taken at State.UpdatedAt (when the last
// play/pause/seek landed). While the room is playing it keeps advancing, so a
// joiner - or a member catching up - must be given the LIVE position (snapshot
// plus the time elapsed since), not the stale snapshot, or they land behind
// everyone else. A paused room has not moved, so its snapshot IS live.
func liveStateOf(room *syncplay.Room) syncplay.SyncCommand {
	posMs := room.State.PositionMs
	if room.State.Playing && !room.State.UpdatedAt.IsZero() {
		if elapsed := time.Since(room.State.UpdatedAt).Milliseconds(); elapsed > 0 {
			posMs += elapsed
		}
	}
	return syncplay.SyncCommand{Type: "state", Playing: room.State.Playing, PositionMs: posMs}
}

// sendTo delivers one message to a single member, and to nobody else.
func (h *Hub) sendTo(roomID, userID string, cmd syncplay.SyncCommand) {
	data, err := json.Marshal(cmd)
	if err != nil {
		return
	}
	h.mu.RLock()
	var sender syncplay.MessageSender
	if room := h.conns[roomID]; room != nil {
		if entry := room[userID]; entry != nil {
			sender = entry.sender
		}
	}
	h.mu.RUnlock()
	if sender == nil {
		return
	}
	if err := sender.SendMessage(data); err != nil {
		slog.Warn("syncplay: send to member failed",
			slog.String("roomID", roomID), slog.String("userID", userID), slog.Any("err", err))
	}
}

// HandleCommand processes a playback command and broadcasts to other room members.
func (h *Hub) HandleCommand(ctx context.Context, roomID, userID, username string, cmd syncplay.SyncCommand) (syncplay.SyncCommand, error) {
	ctx, span := tracing.StartSpan(ctx, "app.syncplay.HandleCommand")
	defer span.End()
	cmd.UserID = userID
	cmd.Username = syncplay.MaskUsername(username)
	cmd.RoomID = roomID

	switch cmd.Type {
	case "play", "pause", "seek":
		room, err := h.repo.Get(ctx, roomID)
		if err != nil || room == nil {
			return cmd, fmt.Errorf("get room: %w", err)
		}
		// Host-only: playback control (play/pause/seek) is driven by the host
		// so a guest can't desync or grief the watch party. The frontend
		// already hides these controls for non-hosts; this is the server-side
		// enforcement (a raw WebSocket client could otherwise send them).
		if string(room.HostID) != userID {
			return cmd, nil
		}
		state := syncplay.PlaybackState{
			Playing:    cmd.Type == "play",
			PositionMs: cmd.PositionMs,
			UpdatedAt:  time.Now().UTC(),
			UpdatedBy:  shared.UserID(userID),
		}
		if cmd.Type == "pause" {
			state.Playing = false
		}
		if cmd.Type == "seek" {
			state.Playing = room.State.Playing
		}
		if err := h.repo.UpdateState(ctx, roomID, state); err != nil {
			return cmd, fmt.Errorf("update room state: %w", err)
		}
		h.broadcast(roomID, userID, cmd)
	case "catch_up":
		// "Put ME back with the room", the mirror image of resync. It moves the
		// asker alone and broadcasts nothing: a viewer who drifted, or who
		// paused for a minute, can rejoin the group without anyone else's
		// picture jumping. Members only - a room's position is not public.
		room, err := h.repo.Get(ctx, roomID)
		if err != nil || room == nil {
			return cmd, fmt.Errorf("get room: %w", err)
		}
		if !room.IsMember(userID) {
			return cmd, nil
		}
		h.sendTo(roomID, userID, liveStateOf(room))
		return cmd, nil

	case "resync":
		// The v2 "everyone sync to me": ANY member - not just the host - can pull
		// the whole party to their current position and resume. Unlike host-only
		// play/pause/seek, resync is intentionally open: v2 playback control is
		// local, and this explicit regroup is the only cross-member broadcast a
		// non-host can trigger. Only actual members may send it.
		room, err := h.repo.Get(ctx, roomID)
		if err != nil || room == nil {
			return cmd, fmt.Errorf("get room: %w", err)
		}
		if !room.IsMember(userID) {
			return cmd, nil
		}
		if err := h.repo.UpdateState(ctx, roomID, syncplay.PlaybackState{
			Playing:    true,
			PositionMs: cmd.PositionMs,
			UpdatedAt:  time.Now().UTC(),
			UpdatedBy:  shared.UserID(userID),
		}); err != nil {
			return cmd, fmt.Errorf("update room state: %w", err)
		}
		h.broadcast(roomID, userID, cmd)
	case "next", "prev", "setIndex":
		room, err := h.repo.Get(ctx, roomID)
		if err != nil || room == nil {
			return cmd, fmt.Errorf("get room: %w", err)
		}
		if len(room.Queue) == 0 {
			return cmd, nil
		}
		// host-only check
		if string(room.HostID) != userID {
			return cmd, nil
		}
		var idx int
		var mediaID string
		if cmd.Type == "setIndex" {
			// Absolute set: last-write-wins is fine, no read-modify-write race.
			idx = cmd.TrackIndex
			if idx < 0 || idx >= len(room.Queue) {
				return cmd, nil
			}
			mediaID = string(room.Queue[idx])
			if err := h.repo.UpdateTrackIndex(ctx, roomID, idx, mediaID); err != nil {
				return cmd, fmt.Errorf("update track index: %w", err)
			}
		} else {
			// next/prev: apply the delta atomically so two concurrent advances
			// (e.g. a host with two tabs) can't both read the same index and lose
			// an increment (+1 then +1 must land on +2, not +1).
			delta := 1
			if cmd.Type == "prev" {
				delta = -1
			}
			newIdx, mID, changed, advErr := h.repo.AdvanceTrackIndex(ctx, roomID, delta)
			if advErr != nil {
				return cmd, fmt.Errorf("advance track index: %w", advErr)
			}
			if !changed {
				return cmd, nil // out of bounds - no-op
			}
			idx, mediaID = newIdx, mID
		}
		// reset playback state for new track
		state := syncplay.PlaybackState{
			Playing:    true,
			PositionMs: 0,
			UpdatedAt:  time.Now().UTC(),
			UpdatedBy:  shared.UserID(userID),
		}
		if err := h.repo.UpdateState(ctx, roomID, state); err != nil {
			return cmd, fmt.Errorf("update state: %w", err)
		}
		cmd.TrackIndex = idx
		cmd.MediaID = mediaID
		// Queue/track changes are authoritative server state EVERY client must
		// converge on - the host that sent it included. Unlike play/pause/seek
		// (where the sender already acted on its own audio element, so it is
		// skipped to avoid a feedback loop), the frontend does NOT advance the
		// queue locally on send: it waits for this echo. Broadcasting with an
		// empty sender skips no one, so the host actually moves to the next track.
		h.broadcast(roomID, "", cmd)
	}
	return cmd, nil
}

func (h *Hub) broadcast(roomID, senderUserID string, cmd syncplay.SyncCommand) {
	data, err := json.Marshal(cmd)
	if err != nil {
		return
	}

	h.mu.RLock()
	room := h.conns[roomID]
	entries := make(map[string]*connEntry, len(room))
	for uid, e := range room {
		entries[uid] = e
	}
	h.mu.RUnlock()

	for uid, e := range entries {
		if uid == senderUserID {
			continue
		}
		if err := e.sender.SendMessage(data); err != nil {
			slog.Warn("syncplay: send failed", slog.String("room", roomID), slog.String("user", uid), slog.Any("err", err))
		}
	}
}
