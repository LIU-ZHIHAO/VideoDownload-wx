package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"res-downloader/core/shared"
	"strings"
	"time"
)

type pipelineMaterialPayload struct {
	VideoPath        string            `json:"video_path"`
	Title            string            `json:"title"`
	Description      string            `json:"description"`
	SourceURL        string            `json:"source_url"`
	SourceApp        string            `json:"source_app"`
	FileSize         int64             `json:"file_size,omitempty"`
	APIObjectID      string            `json:"api_object_id,omitempty"`
	APIObjectNonceID string            `json:"api_object_nonce_id,omitempty"`
	OtherData        map[string]string `json:"other_data,omitempty"`
}

func (r *Resource) notifyPipelineDownloadDone(mediaInfo shared.MediaInfo) {
	rawEndpoint := strings.TrimSpace(globalConfig.PipelineAPIURL)
	endpoint := pipelineMaterialsEndpoint(rawEndpoint)
	if endpoint == "" {
		if rawEndpoint != "" {
			globalLogger.Esg(fmt.Errorf("invalid url %s", rawEndpoint), "pipeline notification skipped")
		}
		return
	}
	if mediaInfo.SavePath == "" {
		globalLogger.Esg(fmt.Errorf("empty save path"), "skip pipeline notification")
		return
	}

	payload := pipelineMaterialPayload{
		VideoPath:        mediaInfo.SavePath,
		Title:            pipelineTitle(mediaInfo),
		Description:      mediaInfo.Description,
		SourceURL:        mediaInfo.Url,
		SourceApp:        "res-downloader",
		FileSize:         int64(mediaInfo.Size),
		APIObjectID:      mediaInfo.OtherData["wx_api_object_id"],
		APIObjectNonceID: mediaInfo.OtherData["wx_api_object_nonce_id"],
		OtherData:        pipelineOtherData(mediaInfo),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		globalLogger.Esg(err, "marshal pipeline payload failed")
		return
	}

	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		globalLogger.Esg(err, "pipeline notification failed")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		globalLogger.Esg(fmt.Errorf("unexpected status %s", resp.Status), "pipeline notification failed")
		return
	}
	globalLogger.Info().Str("endpoint", endpoint).Str("file", mediaInfo.SavePath).Msg("pipeline notification sent")
}

func pipelineMaterialsEndpoint(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	if strings.TrimRight(parsed.Path, "/") == "" {
		parsed.Path = "/api/v1/materials"
	}
	return parsed.String()
}

func testPipelineAPIURL(raw string) (map[string]interface{}, error) {
	endpoint := pipelineHealthEndpoint(raw)
	if endpoint == "" {
		return nil, fmt.Errorf("pipeline api url is empty or invalid")
	}
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(endpoint)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}
	var data map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

func pipelineHealthEndpoint(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path == "" || path == "/api/v1/materials" {
		parsed.Path = "/health"
	}
	return parsed.String()
}

func pipelineTitle(mediaInfo shared.MediaInfo) string {
	if strings.TrimSpace(mediaInfo.Description) != "" {
		return strings.TrimSpace(mediaInfo.Description)
	}
	if mediaInfo.SavePath != "" {
		name := filepath.Base(mediaInfo.SavePath)
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	return mediaInfo.Id
}

func pipelineOtherData(mediaInfo shared.MediaInfo) map[string]string {
	other := map[string]string{
		"id":           mediaInfo.Id,
		"url_sign":     mediaInfo.UrlSign,
		"domain":       mediaInfo.Domain,
		"classify":     mediaInfo.Classify,
		"suffix":       mediaInfo.Suffix,
		"content_type": mediaInfo.ContentType,
		"status":       shared.DownloadStatusDone,
	}
	if mediaInfo.CoverUrl != "" {
		other["cover_url"] = mediaInfo.CoverUrl
	}
	if mediaInfo.DecodeKey != "" {
		other["decode_key_present"] = "true"
	}
	for key, value := range mediaInfo.OtherData {
		if strings.HasPrefix(key, "wx_") {
			other[key] = value
		}
	}
	return other
}
