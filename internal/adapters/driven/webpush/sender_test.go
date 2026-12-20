package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/domain/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func validKeys(t *testing.T) (pub, priv string) {
	t.Helper()
	priv, pub, err := GenerateVAPIDKeys()
	require.NoError(t, err)
	return pub, priv
}

func newTestSender(t *testing.T, statusCode int) (*Sender, *notification.PushSubscription) {
	t.Helper()
	pub, priv := validKeys(t)
	s := NewSender(pub, priv, "mailto:test@localhost")
	s.httpClient = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: statusCode,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	sub := &notification.PushSubscription{
		Endpoint: "https://push.example.com/send/abc",
		P256dh:   pub,
		Auth:     "dGVzdGF1dGhrZXkx",
	}
	return s, sub
}

func TestSend_Success(t *testing.T) {
	s, sub := newTestSender(t, http.StatusCreated)
	err := s.Send(context.Background(), *sub, "title", "body", nil)
	assert.NoError(t, err)
}

func TestSend_WithData(t *testing.T) {
	s, sub := newTestSender(t, http.StatusCreated)
	err := s.Send(context.Background(), *sub, "title", "body", map[string]string{"url": "/watch/1"})
	assert.NoError(t, err)
}

func TestSend_Gone410(t *testing.T) {
	s, sub := newTestSender(t, http.StatusGone)
	err := s.Send(context.Background(), *sub, "title", "body", nil)
	require.ErrorIs(t, err, notification.ErrSubscriptionGone)
}

func TestSend_ServerError(t *testing.T) {
	s, sub := newTestSender(t, http.StatusInternalServerError)
	err := s.Send(context.Background(), *sub, "title", "body", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status 500")
}

func TestSend_BadRequest(t *testing.T) {
	s, sub := newTestSender(t, http.StatusBadRequest)
	err := s.Send(context.Background(), *sub, "title", "body", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status 400")
}

// bodyLenSender answers 201 and records the size of every body it is sent.
func bodyLenSender(t *testing.T) (*Sender, *notification.PushSubscription, *[]int) {
	t.Helper()
	s, sub := newTestSender(t, http.StatusCreated)
	var sizes []int
	s.httpClient = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		sizes = append(sizes, len(b))
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	return s, sub, &sizes
}

func TestSend_RecordSizePerPlatform(t *testing.T) {
	s, sub, sizes := bodyLenSender(t)
	require.NoError(t, s.Send(context.Background(), *sub, "title", "body", nil))
	sub.Platform = notification.PushPlatformAPNs
	require.NoError(t, s.Send(context.Background(), *sub, "title", "body", nil))
	assert.Equal(t, []int{4096, 2048}, *sizes, "a browser gets a full record, an APNs relay a half one")
}

func TestSend_LongBodyIsShortenedToFit(t *testing.T) {
	s, sub, sizes := bodyLenSender(t)
	sub.Platform = notification.PushPlatformAPNs
	long := strings.Repeat("é", 3000)
	require.NoError(t, s.Send(context.Background(), *sub, "title", long, nil))
	assert.Equal(t, []int{2048}, *sizes)
}

func TestFitPayload(t *testing.T) {
	raw, err := fitPayload("title", "short", nil, 100)
	require.NoError(t, err)
	assert.JSONEq(t, `{"title":"title","body":"short"}`, string(raw))

	raw, err = fitPayload("title", strings.Repeat("abc ", 100), nil, 60)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), 60)
	assert.Contains(t, string(raw), `…"`)

	_, err = fitPayload(strings.Repeat("t", 200), "b", nil, 60)
	require.Error(t, err)
}

// device is the receiving end of a subscription: it holds the private key and
// the auth secret, and opens a message the way a browser or an app does
// (RFC 8291 key derivation, RFC 8188 aes128gcm record).
type device struct {
	priv *ecdh.PrivateKey
	auth []byte
}

func newDevice(t *testing.T) *device {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	require.NoError(t, err)
	return &device{priv: priv, auth: auth}
}

func (d *device) subscription(p notification.PushPlatform) notification.PushSubscription {
	return notification.PushSubscription{
		Endpoint: "https://relay.example/relay-to/production/abc",
		P256dh:   base64.RawURLEncoding.EncodeToString(d.priv.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(d.auth),
		Platform: p,
	}
}

func (d *device) open(t *testing.T, body []byte) map[string]any {
	t.Helper()
	require.Greater(t, len(body), 86)
	salt, rs, idLen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	require.Equal(t, uint32(len(body)), rs, "one record per message")
	asPublic := body[21 : 21+idLen]
	ciphertext := body[21+idLen:]

	serverKey, err := ecdh.P256().NewPublicKey(asPublic)
	require.NoError(t, err)
	shared, err := d.priv.ECDH(serverKey)
	require.NoError(t, err)

	prkKey, err := hkdf.Extract(sha256.New, shared, d.auth)
	require.NoError(t, err)
	keyInfo := "WebPush: info\x00" + string(d.priv.PublicKey().Bytes()) + string(asPublic)
	ikm, err := hkdf.Expand(sha256.New, prkKey, keyInfo, 32)
	require.NoError(t, err)
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	require.NoError(t, err)
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	require.NoError(t, err)
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	require.NoError(t, err)

	block, err := aes.NewCipher(cek)
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	require.NoError(t, err, "the device must be able to decrypt the record")

	plain = bytes.TrimRight(plain, "\x00")
	require.NotEmpty(t, plain)
	require.Equal(t, byte(0x02), plain[len(plain)-1], "last record delimiter")
	var msg map[string]any
	require.NoError(t, json.Unmarshal(plain[:len(plain)-1], &msg))
	return msg
}

func TestSend_DeviceDecryptsEveryRecordSize(t *testing.T) {
	cases := []struct {
		name     string
		platform notification.PushPlatform
		body     string
		size     int
		short    bool
	}{
		{"web", notification.PushPlatformWeb, "Spring is now in your library.", 4096, false},
		{"apns", notification.PushPlatformAPNs, "Spring is now in your library.", 2048, false},
		{"apns, long text", notification.PushPlatformAPNs, strings.Repeat("é", 3000), 2048, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := bodyLenSender(t)
			var sent []byte
			s.httpClient = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				b, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, err
				}
				sent = b
				assert.Equal(t, "aes128gcm", req.Header.Get("Content-Encoding"))
				return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			d := newDevice(t)
			require.NoError(t, s.Send(context.Background(), d.subscription(tc.platform), "New Movie: Spring", tc.body, nil))
			require.Len(t, sent, tc.size)

			msg := d.open(t, sent)
			assert.Equal(t, "New Movie: Spring", msg["title"])
			got, _ := msg["body"].(string)
			if tc.short {
				assert.True(t, strings.HasSuffix(got, "…"), "shortened body ends with an ellipsis")
				assert.True(t, strings.HasPrefix(tc.body, strings.TrimSuffix(got, "…")), "shortened body is a prefix of the text")
				assert.Less(t, len([]rune(got)), 3000)
			} else {
				assert.Equal(t, tc.body, got)
			}
		})
	}
}

func TestNewSender(t *testing.T) {
	s := NewSender("pub", "priv", "mailto:x@y")
	assert.Equal(t, "pub", s.vapidPublicKey)
	assert.Equal(t, "priv", s.vapidPrivateKey)
	assert.Equal(t, "mailto:x@y", s.vapidSubject)
}

func TestGenerateVAPIDKeys(t *testing.T) {
	priv, pub, err := GenerateVAPIDKeys()
	require.NoError(t, err)
	assert.NotEmpty(t, priv)
	assert.NotEmpty(t, pub)
}
