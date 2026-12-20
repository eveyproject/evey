package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	"github.com/eveyproject/evey/internal/domain/library"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

type diagCalibrationFake struct{}

func (diagCalibrationFake) Recalibrate(context.Context) error { return nil }

func (diagCalibrationFake) Current() domaintranscoding.HostCapabilitySnapshot {
	return domaintranscoding.EncodeCapability{
		SoftwareMaxHeight: 1080, HWMaxHeight: 2160, HWBackend: "vaapi", HWDevice: "/dev/dri/private-node",
		CPUSignature: "private-signature", ProbeVersion: 9,
		DetectedBackends: []string{"vaapi"},
		DetectedDevices:  []domaintranscoding.HWDeviceInfo{{Backend: "vaapi", Device: "/dev/dri/private-node", Label: "private-label"}},
		Backends: []domaintranscoding.HWBackendCap{{
			Backend: "vaapi", Device: "/dev/dri/private-node", Codecs: []string{"h264", "hevc"},
			Routes: []string{"sdr"}, FailedRoutes: []string{"tonemap/hevc"}, MaxHeight: 2160,
		}},
	}.Snapshot()
}

func (diagCalibrationFake) HWMode() domaintranscoding.HWMode { return "auto" }

func (diagCalibrationFake) RecentFallbacks() []apptranscoding.HWFallbackEvent { return nil }

func (diagCalibrationFake) Status() apptranscoding.CalibrationStatus {
	return apptranscoding.CalibrationStatus{State: "calibrated", Reason: ""}
}

var diagNow = time.Date(2030, 5, 10, 12, 0, 0, 0, time.UTC)

// privateValues are planted in every field of the log lines the report reads.
var privateValues = []string{
	"Private Holiday", "private.mkv", "/media/films", "alice", "user-77", "item-42", "sess-9",
	"192.168.7.7", "nas.home.example", "hunter2", "private-node", "private-label", "private-signature", "Pixel 9 of Alice",
}

func diagLogLine(t *testing.T, at time.Time, msg string, fields map[string]any) string {
	t.Helper()
	rec := map[string]any{"time": at.Format(time.RFC3339Nano), "level": "WARN", "msg": msg}
	maps.Copy(rec, fields)
	b, err := json.Marshal(rec)
	require.NoError(t, err)
	// searchLogs reads the leading "time" field as slog writes it.
	return `{"time":"` + at.Format(time.RFC3339Nano) + `",` + strings.TrimPrefix(string(b), "{")
}

const diagStderr = "[in#0] Error opening input /media/films/Private Holiday/private.mkv: device creation failed at nas.home.example 192.168.7.7"

func diagTestSources(t *testing.T) diagnosticSources {
	t.Helper()
	dir := t.TempDir()
	lines := []string{
		diagLogLine(t, diagNow.Add(-30*24*time.Hour), logTranscodeVideo, map[string]any{"err": "exit status 9", "media_id": "item-old"}),
		diagLogLine(t, diagNow.Add(-3*time.Hour), logRouteFailed, map[string]any{"backend": "vaapi", "route": "tonemap", "stderr_tail": diagStderr}),
		diagLogLine(t, diagNow.Add(-2*time.Hour), logTranscodeVideo, map[string]any{
			"media_id": "item-42", "session_id": "sess-9", "backend": "vaapi", "codec": "hevc",
			"err": "exit status 187", "stderr_tail": diagStderr,
		}),
		diagLogLine(t, diagNow.Add(-time.Hour), logPlaybackError, map[string]any{
			"media_id": "item-42", "user_id": "user-77", "type": "native_error", "details": "alice could not open Private Holiday",
			"state": "src=/media/films/private.mkv host=nas.home.example", "fatal": true, "code": 4001, "pos_sec": 61.5,
			"device": "EveyMobile/1.0 (Android 15; Pixel 9 of Alice)",
			"diag": map[string]any{
				"renderer": "video", "format_supported": "NO_EXCEEDS_CAPABILITIES", "decoder": "c2.android.hevc.decoder",
				"mime": "video/hevc", "codecs": "hvc1.2.4.L153.B0, alice", "width": 3840, "height": 2160,
				"play_method": "direct_play", "error_code": "ERROR_CODE_DECODING_FAILED",
				"causes": []string{
					"androidx.media3.exoplayer.mediacodec.MediaCodecRenderer$DecoderInitializationException: /media/films/private.mkv",
					"alice password=hunter2",
				},
			},
		}),
		diagLogLine(t, diagNow.Add(-time.Minute), logPlaybackError, map[string]any{
			"media_id": "item-43", "type": "hls_fatal", "details": "bufferAppendError",
			"device": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0 Safari/537.36",
			"diag":   map[string]any{"decoder": "alice", "mime": "alice/private.mkv", "play_method": "alice", "renderer": "alice", "error_code": "alice", "format_supported": "alice"},
		}),
		diagLogLine(t, diagNow, "grpc unary", map[string]any{"path": "/media/films/private.mkv"}),
	}
	logFile := filepath.Join(dir, "evey-"+diagNow.Format(time.DateOnly)+".log")
	require.NoError(t, os.WriteFile(logFile, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	// The scan skips a file last written before the window.
	require.NoError(t, os.Chtimes(logFile, diagNow, diagNow))
	return diagnosticSources{
		server:      func() diagServer { return diagServer{Version: "feat/x", Commit: "abc"} },
		host:        func() diagHost { return diagHost{OS: "linux", Arch: "arm64", CPUs: 4} },
		calibration: diagCalibrationFake{},
		media: func(_ context.Context, id string) *diagMedia {
			if id != "item-42" {
				return nil
			}
			return &diagMedia{Known: true, Container: "matroska", VideoCodec: "hevc", AudioCodec: "eac3", Width: 3840, Height: 2160}
		},
		classify: func(exit error, stderr string) domaintranscoding.FailureClass {
			if exit != nil && strings.Contains(stderr, "device creation failed") {
				return domaintranscoding.FailureHWInit
			}
			return domaintranscoding.FailureUnknown
		},
		logDir: dir,
		now:    func() time.Time { return diagNow },
	}
}

func getDiagnostic(t *testing.T, src diagnosticSources, query string, isAdmin bool) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	registerDiagnosticRoute(mux, validUserValidator(isAdmin), ratelimit.New(1000), src)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/system/diagnostic"+query, nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestDiagnostic_CarriesNothingPrivate(t *testing.T) {
	rec := getDiagnostic(t, diagTestSources(t), "", true)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := strings.ToLower(rec.Body.String())
	for _, private := range privateValues {
		assert.NotContains(t, body, strings.ToLower(private))
	}
	assert.Contains(t, body, "exit status 187", "the planted lines were read")
	assert.NotContains(t, body, "ffmpeg_output\": \"")
}

func TestDiagnostic_KeepsWhatExplainsTheFailures(t *testing.T) {
	rec := getDiagnostic(t, diagTestSources(t), "", true)
	var r diagnosticReport
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &r))

	assert.Equal(t, diagnosticSchema, r.Schema)
	assert.False(t, r.IncludesFFmpegOutput)
	assert.Equal(t, "calibrated", r.Calibration.State)
	assert.Equal(t, 2160, r.Calibration.HWMaxHeight)
	require.Len(t, r.Hardware.Accelerators, 1)
	assert.Equal(t, []string{"tonemap/hevc"}, r.Hardware.Accelerators[0].FailedRoutes)
	require.Len(t, r.Hardware.ProbeFailures, 1)
	assert.Equal(t, "tonemap", r.Hardware.ProbeFailures[0].Route)

	assert.True(t, r.Errors.LogsRead)
	require.Len(t, r.Errors.Transcode, 1, "a failure older than the window is left out")
	tr := r.Errors.Transcode[0]
	assert.Equal(t, "exit status 187", tr.Exit)
	assert.Equal(t, string(domaintranscoding.FailureHWInit), tr.Class)
	assert.Equal(t, "vaapi", tr.Backend)

	require.Len(t, r.Errors.Playback, 2)
	web, phone := r.Errors.Playback[0], r.Errors.Playback[1]
	assert.Equal(t, "bufferAppendError", web.Detail)
	assert.Equal(t, "web-chromium", web.Device)
	assert.Equal(t, "android", phone.Device)
	assert.Equal(t, "ERROR_CODE_DECODING_FAILED", phone.ErrorCode)
	assert.Equal(t, "c2.android.hevc.decoder", phone.Decoder)
	assert.Equal(t, "hvc1.2.4.L153.B0", phone.Codecs)
	assert.Equal(t, "no_exceeds_capabilities", phone.FormatSupported)
	assert.Equal(t, "direct_play", phone.PlayMethod)
	assert.Equal(t, []string{"MediaCodecRenderer$DecoderInitializationException"}, phone.Causes)

	assert.Equal(t, tr.Media, phone.Media, "two errors on one file share its label")
	assert.NotEqual(t, web.Media, phone.Media)
	assert.Equal(t, "hevc", r.Media[phone.Media].VideoCodec)
	assert.False(t, r.Media[web.Media].Known)
}

func TestDiagnostic_FFmpegOutputOnlyOnRequest(t *testing.T) {
	rec := getDiagnostic(t, diagTestSources(t), "?ffmpeg=true", true)
	var r diagnosticReport
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &r))
	assert.True(t, r.IncludesFFmpegOutput)
	assert.Equal(t, diagStderr, r.Errors.Transcode[0].FFmpegOutput)
	assert.Equal(t, diagStderr, r.Hardware.ProbeFailures[0].FFmpegOutput)
}

func TestDiagnostic_FileNameAndEmptyLists(t *testing.T) {
	src := diagTestSources(t)
	src.logDir, src.calibration = filepath.Join(t.TempDir(), "missing"), nil
	rec := getDiagnostic(t, src, "", true)
	assert.Equal(t, `attachment; filename="evey-diagnostic-feat-x-`+diagNow.Format(time.DateOnly)+`.json"`, rec.Header().Get("Content-Disposition"))
	assert.Contains(t, rec.Body.String(), `"playback": []`)
	assert.Contains(t, rec.Body.String(), `"logs_read": false`)
}

func TestDiagnostic_NonAdmin_Forbidden(t *testing.T) {
	assert.Equal(t, http.StatusForbidden, getDiagnostic(t, diagTestSources(t), "", false).Code)
}

type diagLibraryFake struct{ err error }

func (f diagLibraryFake) GetMediaItem(context.Context, string) (*library.MediaItem, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &library.MediaItem{Title: "Private Holiday", File: &library.MediaFile{Path: "/media/films/private.mkv", ContainerFormat: "matroska,webm"}}, nil
}

func (diagLibraryFake) GetMediaStreams(context.Context, string) ([]*library.MediaStream, error) {
	w, h := 1920, 1080
	return []*library.MediaStream{
		{StreamType: library.Video, Codec: "hevc", Width: &w, Height: &h, Title: "Private Holiday"},
		{StreamType: library.Audio, Codec: "eac3"}, {StreamType: library.Audio, Codec: "aac"},
	}, nil
}

func TestDiagMediaLookup_DescribesTheFileWithoutNamingIt(t *testing.T) {
	got := diagMediaLookup(diagLibraryFake{})(t.Context(), "item-42")
	assert.Equal(t, &diagMedia{Known: true, Container: "matroska,webm", VideoCodec: "hevc", AudioCodec: "eac3", Width: 1920, Height: 1080}, got)
	assert.Nil(t, diagMediaLookup(diagLibraryFake{err: errors.New("gone")})(t.Context(), "item-42"))
}

// appendDiagLines adds lines to the planted log, newest last.
func appendDiagLines(t *testing.T, src diagnosticSources, lines ...string) {
	t.Helper()
	logFile := filepath.Join(src.logDir, "evey-"+diagNow.Format(time.DateOnly)+".log")
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(strings.Join(lines, "\n") + "\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	require.NoError(t, os.Chtimes(logFile, diagNow, diagNow))
}

func TestDiagnostic_KilledTranscodeIsNotBlamedOnTheGPU(t *testing.T) {
	src := diagTestSources(t)
	appendDiagLines(t, src, diagLogLine(t, diagNow.Add(-30*time.Second), logTranscodeVideo, map[string]any{
		"media_id": "item-42", "backend": "vaapi", "err": "signal: killed", "stderr_tail": diagStderr,
	}))
	var r diagnosticReport
	require.NoError(t, json.Unmarshal(getDiagnostic(t, src, "", true).Body.Bytes(), &r))
	require.Len(t, r.Errors.Transcode, 2)
	assert.Equal(t, "signal: killed", r.Errors.Transcode[0].Exit)
	assert.Equal(t, string(domaintranscoding.FailureCancelled), r.Errors.Transcode[0].Class,
		"the device error in its last words came from being stopped, not from the GPU")
	assert.Equal(t, string(domaintranscoding.FailureHWInit), r.Errors.Transcode[1].Class)
}

func TestDiagnostic_ANoisyListDoesNotPushTheOthersOut(t *testing.T) {
	src := diagTestSources(t)
	lines := make([]string, 0, diagnosticMaxErrors+20)
	for i := range diagnosticMaxErrors + 20 {
		lines = append(lines, diagLogLine(t, diagNow.Add(-time.Duration(30-i%30)*time.Second), logPlaybackError,
			map[string]any{"media_id": "item-43", "type": "hls_fatal", "details": "bufferStalledError"}))
	}
	appendDiagLines(t, src, lines...)
	var r diagnosticReport
	require.NoError(t, json.Unmarshal(getDiagnostic(t, src, "", true).Body.Bytes(), &r))
	assert.Len(t, r.Errors.Playback, diagnosticMaxErrors)
	assert.Len(t, r.Errors.Transcode, 1)
	assert.Len(t, r.Hardware.ProbeFailures, 1)
}

func TestDiagErrorName_KeepsIdentifiersOnly(t *testing.T) {
	for _, kept := range []string{
		"bufferAppendError", "fragLoadTimeOut", "bufferNudgeOnStall", "bufferSeekOverHole",
		"internalException", "ERROR_CODE_DECODING_FAILED", "ERROR_CODE_IO_BAD_HTTP_STATUS",
	} {
		assert.Equal(t, kept, diagErrorName(kept))
	}
	for _, dropped := range []string{
		"Stallone", "Installation", "Wholesale", "Terror", "alice_error", "Vacances", "STALLONE", "Error",
	} {
		assert.Empty(t, diagErrorName(dropped), dropped)
	}
}
