// Package compat is the one place the plugin API's deprecated fields are
// handled. What the host sends carries both forms (payload_json and the
// Struct payload, occurred_at and the Timestamp, bitrate_bps and the int64
// bitrate, extra_fields_json and the Struct extra_fields). What a plugin
// sends is read in cascade: the typed field, then the *_json field, then the
// deprecated Struct, whose use is logged and recorded for the admin card.
package compat

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	pluginv1 "github.com/eveyproject/evey/gen/plugin/v1"
	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Bounds of a history source user's settings.
const (
	maxHistoryUserTags      = 100
	maxHistoryUserLibraries = 200
	maxHistoryLibraryPaths  = 32
)

// Notification builds an event for a plugin in both forms.
func Notification(pluginID, eventType, source string, payload map[string]any, at time.Time) (*pluginv1.EventNotification, error) {
	js, err := EncodeObject(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal event payload: %w", err)
	}
	n := &pluginv1.EventNotification{
		EventType:   eventType,
		Source:      source,
		PayloadJson: js,
		OccurredAt:  OccurredAt(at),
	}
	// payload_json carries more than a Struct can: a payload with no Struct
	// form still reaches the plugin.
	if s, serr := structpb.NewStruct(payload); serr == nil {
		n.Payload = s //nolint:staticcheck // deprecated, still filled
	} else {
		slog.Debug("event payload has no Struct form, sent as payload_json only",
			slog.String("plugin", pluginID), slog.String("event", eventType), slog.Any("err", serr))
	}
	n.Timestamp = timestamppb.New(at) //nolint:staticcheck // deprecated, still filled
	return n, nil
}

// Answer reads a plugin's EventResponse: the typed results as sent, JSON from
// result_json, else from the deprecated Struct result. A result_json that is
// not a JSON object is an error naming the plugin.
func Answer(ctx context.Context, usage *plugin.APIUsage, pluginID string, resp *pluginv1.EventResponse) (plugin.Answer, error) {
	if !resp.GetHandled() {
		return plugin.Answer{}, nil
	}
	a := plugin.Answer{Handled: true}
	if m := resp.GetMetadata(); m != nil {
		a.Metadata = &plugin.MetadataAnswer{}
		for _, t := range m.GetTexts() {
			a.Metadata.Texts = append(a.Metadata.Texts, plugin.MetadataText{
				Locale: t.GetLocale(), Title: t.GetTitle(), Overview: t.GetOverview(), Tagline: t.GetTagline(),
			})
		}
	}
	if u := resp.GetHistoryUsers(); u != nil {
		a.HistoryUsers = &plugin.HistoryUsersAnswer{Error: u.GetError()}
		for _, hu := range u.GetUsers() {
			out := plugin.HistoryUser{
				ID: hu.GetId(), Name: hu.GetName(), AvatarBase64: hu.GetAvatarBase64(),
				AudioLanguage: hu.GetAudioLanguage(), SubtitleLanguage: hu.GetSubtitleLanguage(), SubtitleMode: hu.GetSubtitleMode(),
				HasParentalLimit: hu.GetHasParentalLimit(), ParentalMaxAge: int(hu.GetParentalMaxAge()),
				AllLibraries: hu.GetAllLibraries(),
			}
			// Bounded here: the import reads a household's settings, not a
			// catalogue, and every value ends in the administrator's page.
			tags := hu.GetBlockedTags()
			out.BlockedTags = append([]string(nil), tags[:min(len(tags), maxHistoryUserTags)]...)
			libs := hu.GetLibraries()
			for _, l := range libs[:min(len(libs), maxHistoryUserLibraries)] {
				paths := l.GetPaths()
				out.Libraries = append(out.Libraries, plugin.SourceLibrary{
					Name: l.GetName(), Paths: append([]string(nil), paths[:min(len(paths), maxHistoryLibraryPaths)]...),
				})
			}
			a.HistoryUsers.Users = append(a.HistoryUsers.Users, out)
		}
	}
	if e := resp.GetHistoryExport(); e != nil {
		a.HistoryExport = &plugin.HistoryExportAnswer{Sent: int(e.GetSent()), Error: e.GetError()}
	}
	if f := resp.GetRequestFulfill(); f != nil {
		a.RequestFulfill = &plugin.RequestFulfillAnswer{Accepted: f.GetAccepted(), ExternalRef: f.GetExternalRef(), Message: f.GetMessage()}
	}
	js, err := DecodeObject("result_json", resp.GetResultJson())
	if err != nil {
		return plugin.Answer{}, fmt.Errorf("plugin %s: %w", pluginID, err)
	}
	a.JSON = js
	legacy := resp.Result //nolint:staticcheck // deprecated, read last
	if legacy == nil {
		return a, nil
	}
	usage.Use(ctx, pluginID, plugin.FieldEventResponseResult)
	warnKindless(ctx, pluginID, "EventResponse.result", legacy)
	if a.JSON == nil {
		a.JSON = legacy.AsMap()
		a.LegacyStruct = true
	}
	return a, nil
}

// EmitPayload reads an EmitEvent payload: payload_json, else the deprecated
// Struct payload. Never nil on success. The error is the caller's
// InvalidArgument.
func EmitPayload(ctx context.Context, usage *plugin.APIUsage, pluginID string, req *pluginv1.EmitEventRequest) (map[string]any, error) {
	payload, err := DecodeObject("payload_json", req.GetPayloadJson())
	if err != nil {
		return nil, err
	}
	if legacy := req.Payload; legacy != nil { //nolint:staticcheck // deprecated, read last
		usage.Use(ctx, pluginID, plugin.FieldEmitEventPayload)
		warnKindless(ctx, pluginID, "EmitEventRequest.payload", legacy)
		if payload == nil {
			payload = legacy.AsMap()
		}
	}
	if payload == nil {
		payload = map[string]any{}
	}
	return payload, nil
}

// warnKindless logs the Struct values a plugin left without a kind: read as
// null, which is rarely what the plugin meant.
func warnKindless(ctx context.Context, pluginID, field string, s *structpb.Struct) {
	if paths := KindlessPaths(s); len(paths) > 0 {
		slog.WarnContext(ctx, "plugin sent a Struct value with no kind set, read as null",
			slog.String("plugin", pluginID), slog.String("field", field), slog.Any("paths", paths))
	}
}

// MediaItem is an item as the plugin API carries it. extra holds the item's
// extra fields, sent in both forms when there are any.
func MediaItem(item *library.MediaItem, extra map[string]any) *pluginv1.MediaItem {
	if item == nil {
		return nil
	}
	pb := &pluginv1.MediaItem{
		Id:        string(item.ID),
		LibraryId: string(item.LibraryID),
		ParentId:  item.ParentID,
		Type:      string(item.Type),
		Title:     item.Title,
		Overview:  item.Overview,
	}
	if item.File != nil {
		pb.FilePath = item.File.Path
	}
	if item.Catalog != nil {
		pb.Genres = item.Catalog.Genres
		if item.Catalog.Year != nil {
			pb.Year = int32(*item.Catalog.Year)
		}
		if item.Catalog.ProviderIDs != nil {
			pb.ProviderIds = item.Catalog.ProviderIDs
		}
	}
	if len(extra) > 0 {
		if js, err := EncodeObject(extra); err == nil {
			pb.ExtraFieldsJson = js
		}
		if s, err := structpb.NewStruct(extra); err == nil {
			pb.ExtraFields = s //nolint:staticcheck // deprecated, still filled
		}
	}
	return pb
}

// MediaStream is a stream as the plugin API carries it: bitrate_bps (int32,
// clamped) and the deprecated int64 bitrate.
func MediaStream(st *library.MediaStream) *pluginv1.MediaStream {
	if st == nil {
		return nil
	}
	pb := &pluginv1.MediaStream{
		Index:      ClampInt32(int64(st.StreamIndex)),
		StreamType: string(st.StreamType),
		Codec:      st.Codec,
		Language:   st.Language,
		Title:      st.Title,
		Default:    st.IsDefault,
	}
	if st.Width != nil {
		pb.Width = ClampInt32(int64(*st.Width))
	}
	if st.Height != nil {
		pb.Height = ClampInt32(int64(*st.Height))
	}
	if st.BitDepth != nil {
		pb.BitDepth = ClampInt32(int64(*st.BitDepth))
	}
	if st.Channels != nil {
		pb.Channels = ClampInt32(int64(*st.Channels))
	}
	if st.HDRType != nil {
		pb.HdrType = *st.HDRType
	}
	if st.Bitrate != nil {
		pb.Bitrate = *st.Bitrate //nolint:staticcheck // deprecated, still filled
		pb.BitrateBps = ClampInt32(*st.Bitrate)
	}
	return pb
}

// ClampInt32 keeps v in the int32 range the plugin API uses.
func ClampInt32(v int64) int32 {
	return int32(max(min(v, math.MaxInt32), math.MinInt32))
}
