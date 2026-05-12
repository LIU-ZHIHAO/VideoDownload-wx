package core

import (
	"io"
	"os"
	"res-downloader/core/shared"
	"strings"
	"sync"
	"testing"
)

func TestParseContentRangeTotal(t *testing.T) {
	r := &Resource{}
	if got := r.parseContentRangeTotal("bytes 0-262143/157286400"); got != 157286400 {
		t.Fatalf("expected content range total, got %d", got)
	}
	if got := r.parseContentRangeTotal("bytes 0-1023/*"); got != 0 {
		t.Fatalf("expected unknown total to be ignored, got %d", got)
	}
}

func TestShouldRecordPlaybackFallback(t *testing.T) {
	r := &Resource{}
	playback := wxPlaybackRecord{
		RawURL:        "https://finder.video.qq.com/251/20302/stodownload?encfilekey=abc&token=def",
		ContentLength: 262144,
		RangeHeader:   "bytes=0-",
		ContentRange:  "bytes 0-262143/157286400",
	}
	if !r.shouldRecordPlaybackFallback(playback, r.playbackTotalSize(playback)) {
		t.Fatal("expected initial video range with total size to be accepted")
	}

	playback.RangeHeader = "bytes=262144-"
	if !r.shouldRecordPlaybackFallback(playback, r.playbackTotalSize(playback)) {
		t.Fatal("expected non-initial range with total video size to be accepted")
	}

	playback.RangeHeader = "bytes=0-"
	playback.ContentRange = "bytes 0-43851/43852"
	if r.shouldRecordPlaybackFallback(playback, r.playbackTotalSize(playback)) {
		t.Fatal("expected tiny fallback stream to be ignored")
	}
	if got := r.playbackFallbackRejectReason(playback, r.playbackTotalSize(playback)); got != "too_small_or_unknown_total" {
		t.Fatalf("expected small stream rejection reason, got %q", got)
	}
}

func TestPlaybackURLSignUsesStableEncfilekey(t *testing.T) {
	r := &Resource{}
	a := r.playbackURLSign("https://finder.video.qq.com/251/20302/stodownload?encfilekey=abc&token=one")
	b := r.playbackURLSign("https://finder.video.qq.com/251/20302/stodownload?encfilekey=abc&token=two")
	c := r.playbackURLSign("https://finder.video.qq.com/251/20302/stodownload?encfilekey=other&token=one")

	if a != b {
		t.Fatal("expected token changes for same encfilekey to dedupe")
	}
	if a == c {
		t.Fatal("expected different encfilekey values to produce distinct signs")
	}
}

func TestCloneMediaInfoForUpdateCopiesOtherData(t *testing.T) {
	original := shared.MediaInfo{
		UrlSign: "candidate-1",
		OtherData: map[string]string{
			"wx_role": "candidate",
		},
	}

	cloned := cloneMediaInfoForUpdate(original)
	cloned.OtherData["wx_role"] = "playback"
	cloned.OtherData["wx_match_status"] = "playback_matched"

	if got := original.OtherData["wx_role"]; got != "candidate" {
		t.Fatalf("expected original role to remain candidate, got %q", got)
	}
	if _, ok := original.OtherData["wx_match_status"]; ok {
		t.Fatal("expected original map not to receive cloned status")
	}
}

func TestCanSwitchWxTargetWhenLockedTargetDoesNotMatchCurrentPlayback(t *testing.T) {
	r := &Resource{}
	locked := shared.MediaInfo{
		Url:     "https://finder.video.qq.com/old/stodownload?encfilekey=old&token=one",
		UrlSign: "old",
		OtherData: map[string]string{
			"wx_role":         "playback",
			"wx_match_status": "playback_matched",
		},
	}
	r.wxCandidates.Store(locked.UrlSign, locked)

	next := shared.MediaInfo{
		Url:     "https://finder.video.qq.com/new/stodownload?encfilekey=new&token=two",
		UrlSign: "new",
		OtherData: map[string]string{
			"wx_capture_type": "1",
		},
	}
	playback := wxPlaybackRecord{RawURL: next.Url}

	if !r.canSwitchWxTarget(locked.UrlSign, next, playback) {
		t.Fatal("expected stale locked playback target not to block a new playback URL")
	}
}

func TestCanSwitchWxTargetKeepsCurrentPlaybackForNonDetailCandidate(t *testing.T) {
	r := &Resource{}
	locked := shared.MediaInfo{
		Url:     "https://finder.video.qq.com/current/stodownload?encfilekey=same&token=one",
		UrlSign: "current",
		OtherData: map[string]string{
			"wx_role":         "playback",
			"wx_match_status": "playback_matched",
		},
	}
	r.wxCandidates.Store(locked.UrlSign, locked)

	next := shared.MediaInfo{
		Url:     "https://finder.video.qq.com/current/stodownload?encfilekey=same&token=two",
		UrlSign: "same-candidate",
		OtherData: map[string]string{
			"wx_capture_type": "1",
		},
	}
	playback := wxPlaybackRecord{RawURL: next.Url}

	if r.canSwitchWxTarget(locked.UrlSign, next, playback) {
		t.Fatal("expected current playback target to remain locked for non-detail candidates")
	}
}

func TestWechatFinderDownloadsUseSingleTask(t *testing.T) {
	r := &Resource{}
	oldConfig := globalConfig
	defer func() {
		globalConfig = oldConfig
	}()
	globalConfig = &Config{TaskNumber: 8}

	media := shared.MediaInfo{Classify: "video"}
	if got := r.downloadTaskNumber("https://finder.video.qq.com/251/stodownload?encfilekey=abc&token=def", media); got != 1 {
		t.Fatalf("expected finder video downloads to use one task, got %d", got)
	}
	if got := r.downloadTaskNumber("https://example.com/video.mp4", media); got != 8 {
		t.Fatalf("expected non-WeChat downloads to keep configured task count, got %d", got)
	}
}

func TestRecordWxCandidateDoesNotDemoteExistingPlayback(t *testing.T) {
	r := &Resource{}
	existing := shared.MediaInfo{
		Url:     "https://finder.video.qq.com/current/stodownload?encfilekey=same&token=one",
		UrlSign: "same",
		OtherData: map[string]string{
			"wx_role":         "playback",
			"wx_match_status": "playback_matched",
			"wx_match_score":  "500",
			"wx_playback_url": "https://finder.video.qq.com/current/stodownload?encfilekey=same&token=two",
		},
	}
	r.wxCandidates.Store(existing.UrlSign, existing)

	incoming := shared.MediaInfo{
		Url:     existing.Url,
		UrlSign: existing.UrlSign,
		OtherData: map[string]string{
			"wx_capture_type": "1",
		},
	}
	merged := r.recordWxCandidate(incoming)

	if got := merged.OtherData["wx_role"]; got != "playback" {
		t.Fatalf("expected candidate update to preserve playback role, got %q", got)
	}
	if got := merged.OtherData["wx_match_status"]; got != "playback_matched" {
		t.Fatalf("expected playback match status to be preserved, got %q", got)
	}
	if got := merged.OtherData["wx_playback_url"]; got == "" {
		t.Fatal("expected playback URL to be preserved")
	}
}

func TestSelectWxTargetSendsDemotionWhenExactPlaybackOnly(t *testing.T) {
	r := &Resource{}
	oldConfig := globalConfig
	oldApp := appOnce
	oldHTTP := httpServerOnce
	defer func() {
		globalConfig = oldConfig
		appOnce = oldApp
		httpServerOnce = oldHTTP
	}()
	globalConfig = &Config{ExactPlaybackOnly: true}
	appOnce = &App{Headless: true}
	httpServerOnce = &HttpServer{}

	oldPlayback := shared.MediaInfo{
		Id:       "old-id",
		Url:      "https://finder.video.qq.com/old/stodownload?encfilekey=old&token=one",
		UrlSign:  "old",
		Classify: "video",
		OtherData: map[string]string{
			"wx_role":            "playback",
			"wx_match_status":    "playback_matched",
			"wx_candidate_order": "1",
		},
	}
	newCandidate := shared.MediaInfo{
		Id:       "new-id",
		Url:      "https://finder.video.qq.com/new/stodownload?encfilekey=new&token=two",
		UrlSign:  "new",
		Classify: "video",
		OtherData: map[string]string{
			"wx_role":            "candidate",
			"wx_candidate_order": "2",
		},
	}
	r.wxCandidates.Store(oldPlayback.UrlSign, oldPlayback)
	r.wxCandidates.Store(newCandidate.UrlSign, newCandidate)
	r.setWxTarget(oldPlayback.UrlSign)

	output := captureStdout(t, func() {
		if !r.selectWxTarget(wxPlaybackRecord{RawURL: newCandidate.Url}) {
			t.Fatal("expected new candidate to become playback")
		}
	})

	if !strings.Contains(output, "event=resourceUpdated") {
		t.Fatalf("expected old playback demotion to send resourceUpdated, got %q", output)
	}
	if !strings.Contains(output, `"UrlSign":"old"`) {
		t.Fatalf("expected demotion event for old playback, got %q", output)
	}
	if !strings.Contains(output, `"wx_match_status":"playback_replaced"`) {
		t.Fatalf("expected demotion event to mark playback_replaced, got %q", output)
	}
	if !strings.Contains(output, "event=newResources") {
		t.Fatalf("expected new playback to still be sent as newResources, got %q", output)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	original := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	defer func() {
		os.Stdout = original
	}()

	fn()

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestConcurrentRecordWxCandidateAndPlayback(t *testing.T) {
	oldConfig := globalConfig
	oldApp := appOnce
	oldHTTP := httpServerOnce
	oldLogger := globalLogger
	defer func() {
		globalConfig = oldConfig
		appOnce = oldApp
		httpServerOnce = oldHTTP
		globalLogger = oldLogger
	}()
	globalConfig = &Config{ExactPlaybackOnly: false}
	appOnce = &App{Headless: true}
	httpServerOnce = &HttpServer{}
	globalLogger = NewLogger(false, "")

	r := &Resource{}
	r.resType = map[string]bool{"all": true, "video": true}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			candidate := shared.MediaInfo{
				Id:       "candidate-" + string(rune('A'+idx)),
				Url:      "https://finder.video.qq.com/251/20302/stodownload?encfilekey=key" + string(rune('A'+idx)) + "&token=tok" + string(rune('A'+idx)),
				UrlSign:  "sign-" + string(rune('A'+idx)),
				Classify: "video",
				Suffix:   ".mp4",
				OtherData: map[string]string{
					"wx_capture_type": "1",
				},
			}
			r.recordWxCandidate(candidate)
		}(i)
	}

	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			playback := wxPlaybackRecord{
				RawURL:        "https://finder.video.qq.com/251/20302/stodownload?encfilekey=key" + string(rune('A'+idx)) + "&token=tok" + string(rune('A'+idx)),
				ContentLength: 1024 * 1024,
				RangeHeader:   "bytes=0-1048575",
				ContentRange:  "bytes 0-1048575/10485760",
			}
			r.recordWxPlayback(playback.RawURL, playback.ContentLength, playback.RangeHeader, playback.ContentRange)
		}(i)
	}

	wg.Wait()

	count := 0
	r.wxCandidates.Range(func(_, _ interface{}) bool {
		count++
		return true
	})
	if count == 0 {
		t.Fatal("expected at least one candidate after concurrent operations")
	}
}
