package plugins

import (
	"encoding/json"
	"res-downloader/core/shared"
	"testing"
	"time"
)

func TestHandleMediaUsesUrlTokenWhenDeduplicating(t *testing.T) {
	marked := map[string]bool{}
	var sent []shared.MediaInfo
	sentCh := make(chan shared.MediaInfo, 2)
	plugin := &QqPlugin{}
	plugin.SetBridge(&shared.Bridge{
		GetResType: func(key string) (bool, bool) {
			return key == "all" || key == "video", true
		},
		MediaIsMarked: func(key string) bool {
			return marked[key]
		},
		MarkMedia: func(key string) {
			marked[key] = true
		},
		RecordCandidate: func(mediaInfo shared.MediaInfo) shared.MediaInfo {
			return mediaInfo
		},
		Send: func(_ string, data interface{}) {
			if mediaInfo, ok := data.(shared.MediaInfo); ok {
				sentCh <- mediaInfo
			}
		},
	})

	plugin.handleMedia(wxMediaPayload("https://finder.video.qq.com/251/20302/stodownload?encfilekey=base", "&token=first"), "1")
	plugin.handleMedia(wxMediaPayload("https://finder.video.qq.com/251/20302/stodownload?encfilekey=base", "&token=second"), "1")

	deadline := time.After(time.Second)
	for len(sent) < 2 {
		select {
		case mediaInfo := <-sentCh:
			sent = append(sent, mediaInfo)
		case <-deadline:
			t.Fatalf("expected two distinct resources, got %d", len(sent))
		}
	}
	if len(sent) != 2 {
		t.Fatalf("expected two distinct resources, got %d", len(sent))
	}
	if sent[0].Url == sent[1].Url {
		t.Fatalf("expected different final URLs, got %q", sent[0].Url)
	}
	if sent[0].UrlSign == sent[1].UrlSign {
		t.Fatalf("expected different URL signs for tokenized URLs, got %q", sent[0].UrlSign)
	}
}

func TestHandleMediaSuppressesCandidatesWhenExactPlaybackOnly(t *testing.T) {
	marked := map[string]bool{}
	sentCh := make(chan shared.MediaInfo, 1)
	plugin := &QqPlugin{}
	plugin.SetBridge(&shared.Bridge{
		GetResType: func(key string) (bool, bool) {
			return key == "all" || key == "video", true
		},
		MediaIsMarked: func(key string) bool {
			return marked[key]
		},
		MarkMedia: func(key string) {
			marked[key] = true
		},
		RecordCandidate: func(mediaInfo shared.MediaInfo) shared.MediaInfo {
			mediaInfo.OtherData["wx_role"] = "candidate"
			return mediaInfo
		},
		GetConfig: func(key string) interface{} {
			if key == "ExactPlaybackOnly" {
				return true
			}
			return nil
		},
		Send: func(_ string, data interface{}) {
			if mediaInfo, ok := data.(shared.MediaInfo); ok {
				sentCh <- mediaInfo
			}
		},
	})

	plugin.handleMedia(wxMediaPayload("https://finder.video.qq.com/251/20302/stodownload?encfilekey=base", "&token=first"), "1")

	select {
	case mediaInfo := <-sentCh:
		t.Fatalf("expected candidate to be hidden, sent %q", mediaInfo.Url)
	case <-time.After(100 * time.Millisecond):
	}
}

func wxMediaPayload(rawURL string, token string) []byte {
	body := map[string]interface{}{
		"objectDesc": map[string]interface{}{
			"description": "test video",
			"media": []interface{}{
				map[string]interface{}{
					"url":      rawURL,
					"urlToken": token,
					"fileSize": float64(1024),
				},
			},
		},
	}
	raw, _ := json.Marshal(body)
	return raw
}
