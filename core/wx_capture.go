package core

import (
	"net/url"
	"res-downloader/core/shared"
	"strconv"
	"strings"
)

type wxPlaybackRecord struct {
	RawURL        string
	ContentLength int64
	RangeHeader   string
	ContentRange  string
}

func cloneMediaInfoForUpdate(mediaInfo shared.MediaInfo) shared.MediaInfo {
	cloned := mediaInfo
	if mediaInfo.OtherData != nil {
		cloned.OtherData = make(map[string]string, len(mediaInfo.OtherData))
		for key, value := range mediaInfo.OtherData {
			cloned.OtherData[key] = value
		}
	}
	return cloned
}

func (r *Resource) recordWxCandidate(mediaInfo shared.MediaInfo) shared.MediaInfo {
	mediaInfo = cloneMediaInfoForUpdate(mediaInfo)
	if mediaInfo.OtherData == nil {
		mediaInfo.OtherData = map[string]string{}
	}
	if mediaInfo.OtherData["wx_candidate_order"] == "" {
		mediaInfo.OtherData["wx_candidate_order"] = strconv.FormatInt(r.wxCandidateSeq.Add(1), 10)
	}
	if mediaInfo.OtherData["wx_role"] == "" && mediaInfo.OtherData["wx_capture_type"] == "2" {
		mediaInfo.OtherData["wx_role"] = "detail"
	}
	if mediaInfo.OtherData["wx_role"] == "" && mediaInfo.OtherData["wx_capture_type"] == "1" {
		mediaInfo.OtherData["wx_role"] = "page_object"
	}
	if mediaInfo.OtherData["wx_role"] == "" {
		mediaInfo.OtherData["wx_role"] = "candidate"
	}
	r.setWxIdentity(mediaInfo)
	r.setWxApiParams(mediaInfo)
	mediaInfo = r.markDuplicateCandidate(mediaInfo)
	if mediaInfo.OtherData["wx_match_status"] == "" {
		if mediaInfo.OtherData["wx_capture_type"] == "2" {
			mediaInfo.OtherData["wx_match_status"] = "detail_object_desc"
		} else {
			if mediaInfo.OtherData["wx_capture_type"] == "1" {
				mediaInfo.OtherData["wx_match_status"] = "page_media_getter"
			} else {
				mediaInfo.OtherData["wx_match_status"] = "waiting_playback"
			}
		}
	}
	mediaInfo = r.preserveExistingWxPlayback(mediaInfo)

	r.wxCandidatesMux.Lock()
	r.wxCandidates.Store(mediaInfo.UrlSign, mediaInfo)
	r.wxPlaybacks.Range(func(_, value interface{}) bool {
		playback, ok := value.(wxPlaybackRecord)
		if ok && r.selectWxTargetLocked(playback) {
			return false
		}
		return true
	})
	r.wxCandidatesMux.Unlock()

	return mediaInfo
}

func (r *Resource) preserveExistingWxPlayback(mediaInfo shared.MediaInfo) shared.MediaInfo {
	existingValue, ok := r.wxCandidates.Load(mediaInfo.UrlSign)
	if !ok {
		return mediaInfo
	}
	existing, ok := existingValue.(shared.MediaInfo)
	if !ok || existing.OtherData["wx_role"] != "playback" {
		return mediaInfo
	}
	if mediaInfo.OtherData["wx_role"] == "playback" || mediaInfo.OtherData["wx_match_status"] == "playback_replaced" {
		return mediaInfo
	}

	mediaInfo.OtherData["wx_role"] = existing.OtherData["wx_role"]
	for _, key := range []string{
		"wx_match_status",
		"wx_match_score",
		"wx_playback_url",
		"wx_playback_range",
		"wx_playback_content_range",
		"wx_playback_bytes",
	} {
		if value := existing.OtherData[key]; value != "" {
			mediaInfo.OtherData[key] = value
		}
	}
	return mediaInfo
}

func (r *Resource) markDuplicateCandidate(mediaInfo shared.MediaInfo) shared.MediaInfo {
	identity := mediaInfo.OtherData["wx_identity_id"]
	if identity != "" {
		if existing, loaded := r.wxDuplicateMap.LoadOrStore("identity|"+identity, mediaInfo.UrlSign); loaded {
			existingSign, _ := existing.(string)
			if existingSign != "" && existingSign != mediaInfo.UrlSign {
				mediaInfo.OtherData["wx_duplicate_of"] = existingSign
				if mediaInfo.OtherData["wx_role"] != "detail" {
					mediaInfo.OtherData["wx_role"] = "duplicate"
				}
				mediaInfo.OtherData["wx_match_status"] = "same_identity"
				return mediaInfo
			}
		}
	}

	key := r.duplicateKey(mediaInfo)
	if key == "" {
		return mediaInfo
	}
	if existing, loaded := r.wxDuplicateMap.LoadOrStore(key, mediaInfo.UrlSign); loaded {
		existingSign, _ := existing.(string)
		if existingSign != "" && existingSign != mediaInfo.UrlSign {
			mediaInfo.OtherData["wx_duplicate_of"] = existingSign
			if mediaInfo.OtherData["wx_role"] != "detail" {
				mediaInfo.OtherData["wx_role"] = "duplicate"
			}
			mediaInfo.OtherData["wx_match_status"] = "same_description_and_size"
		}
	}
	return mediaInfo
}

func (r *Resource) setWxIdentity(mediaInfo shared.MediaInfo) {
	if mediaInfo.OtherData == nil || mediaInfo.OtherData["wx_identity_id"] != "" {
		return
	}
	keys := []string{
		"wx_object_draftObjectId",
		"wx_object_draft_object_id",
		"wx_object_objectId",
		"wx_object_objectID",
		"wx_object_object_id",
		"wx_object_id",
		"wx_object_desc_draftObjectId",
		"wx_object_desc_draft_object_id",
		"wx_object_desc_objectId",
		"wx_object_desc_objectID",
		"wx_object_desc_object_id",
		"wx_object_desc_id",
		"wx_object_nested_draftObjectId",
		"wx_object_nested_objectId",
	}
	for _, key := range keys {
		value := strings.TrimSpace(mediaInfo.OtherData[key])
		if r.isValidWxIdentity(value) {
			mediaInfo.OtherData["wx_identity_id"] = value
			return
		}
	}
}

func (r *Resource) setWxApiParams(mediaInfo shared.MediaInfo) {
	if mediaInfo.OtherData == nil {
		return
	}
	if mediaInfo.OtherData["wx_api_object_id"] == "" {
		for _, key := range []string{
			"wx_object_detailRequest_objectid",
			"wx_object_detailRequest_objectId",
			"wx_object_detailRequest_objectID",
			"wx_object_draftObjectId",
			"wx_object_draft_object_id",
			"wx_object_objectId",
			"wx_object_objectID",
			"wx_object_object_id",
			"wx_object_desc_draftObjectId",
			"wx_object_desc_draft_object_id",
			"wx_object_desc_objectId",
			"wx_object_desc_objectID",
			"wx_object_desc_object_id",
			"wx_object_nested_draftObjectId",
			"wx_object_nested_objectId",
		} {
			value := strings.TrimSpace(mediaInfo.OtherData[key])
			if r.isValidWxIdentity(value) {
				mediaInfo.OtherData["wx_api_object_id"] = value
				break
			}
		}
		if mediaInfo.OtherData["wx_api_object_id"] == "" {
			mediaInfo.OtherData["wx_api_object_id"] = r.wxDebugFieldValue(mediaInfo.OtherData, []string{
				"detailRequest.objectid",
				"detailRequest.objectId",
				"detailRequest.objectID",
				"objectDesc.objectid",
				"objectDesc.objectId",
				"objectDesc.objectID",
			})
		}
	}
	if mediaInfo.OtherData["wx_api_object_nonce_id"] == "" {
		for _, key := range []string{
			"wx_object_detailRequest_objectNonceId",
			"wx_object_detailRequest_objectNonceID",
			"wx_object_detailRequest_object_nonce_id",
			"wx_object_objectNonceId",
			"wx_object_objectNonceID",
			"wx_object_object_nonce_id",
			"wx_object_objectNonce",
			"wx_object_nonceId",
			"wx_object_nonceID",
			"wx_object_nonce_id",
			"wx_object_nonce",
			"wx_object_nid",
			"wx_object_desc_objectNonceId",
			"wx_object_desc_objectNonceID",
			"wx_object_desc_object_nonce_id",
			"wx_object_desc_objectNonce",
			"wx_object_desc_nonceId",
			"wx_object_desc_nonceID",
			"wx_object_desc_nonce_id",
			"wx_object_desc_nonce",
			"wx_object_desc_nid",
			"wx_object_nested_nonceId",
			"wx_object_nested_feedId",
			"wx_object_feedId",
			"wx_object_feed_id",
			"wx_object_desc_feedId",
			"wx_object_desc_feed_id",
		} {
			value := strings.TrimSpace(mediaInfo.OtherData[key])
			if r.isValidWxIdentity(value) {
				mediaInfo.OtherData["wx_api_object_nonce_id"] = value
				break
			}
		}
		if mediaInfo.OtherData["wx_api_object_nonce_id"] == "" {
			mediaInfo.OtherData["wx_api_object_nonce_id"] = r.wxDebugFieldValue(mediaInfo.OtherData, []string{
				"detailRequest.objectNonceId",
				"detailRequest.objectNonceID",
				"detailRequest.object_nonce_id",
				"objectNonceId",
			})
		}
	}
}

func (r *Resource) isValidWxIdentity(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" || value == "0" || value == "0.0" || strings.EqualFold(value, "null") || strings.EqualFold(value, "undefined") {
		return false
	}
	return true
}

func (r *Resource) wxDebugFieldValue(otherData map[string]string, names []string) string {
	for _, debugKey := range []string{"wx_object_debug_fields", "wx_object_desc_debug_fields"} {
		for _, line := range strings.Split(otherData[debugKey], "\n") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				continue
			}
			name := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			for _, expected := range names {
				if name == expected && r.isValidWxIdentity(value) {
					return value
				}
			}
		}
	}
	return ""
}

func (r *Resource) duplicateKey(mediaInfo shared.MediaInfo) string {
	desc := r.normalizedDescription(mediaInfo.Description)
	if desc == "" || mediaInfo.Size <= 0 {
		return ""
	}
	return desc + "|" + strconv.FormatInt(int64(mediaInfo.Size), 10)
}

func (r *Resource) normalizedDescription(desc string) string {
	desc = strings.TrimSpace(desc)
	desc = strings.Join(strings.Fields(desc), "")
	return desc
}

func (r *Resource) recordWxPlayback(rawURL string, contentLength int64, rangeHeader string, contentRange string) {
	if rawURL == "" {
		return
	}
	playback := wxPlaybackRecord{
		RawURL:        rawURL,
		ContentLength: contentLength,
		RangeHeader:   rangeHeader,
		ContentRange:  contentRange,
	}
	r.wxPlaybacks.Store(shared.Md5(rawURL), playback)

	totalSize := r.playbackTotalSize(playback)
	action := "matched_candidate"
	reason := ""
	matched := r.selectWxTarget(playback)
	if !matched {
		action = "fallback_skipped"
		reason = r.playbackFallbackRejectReason(playback, totalSize)
		if reason == "" && r.recordWxPlaybackFallback(playback, totalSize) {
			matched = true
			action = "fallback_recorded"
		}
	}
	locked := r.lockedWxTarget()
	httpServerOnce.send("wxPlayback", map[string]interface{}{
		"url":          rawURL,
		"bytes":        contentLength,
		"total":        totalSize,
		"range":        rangeHeader,
		"contentRange": contentRange,
		"matched":      matched,
		"action":       action,
		"reason":       reason,
		"urlSign":      r.playbackURLSign(rawURL),
		"candidate":    r.wxCandidateCount(),
		"locked":       locked,
	})
}

func (r *Resource) recordWxPlaybackFallback(playback wxPlaybackRecord, totalSize int64) bool {
	urlSign := r.playbackURLSign(playback.RawURL)

	r.wxCandidatesMux.Lock()
	defer r.wxCandidatesMux.Unlock()

	if existing, ok := r.wxCandidates.Load(urlSign); ok {
		if mediaInfo, ok := existing.(shared.MediaInfo); ok {
			r.markWxTarget(mediaInfo, playback, 1000)
			return true
		}
	}

	mediaInfo := shared.MediaInfo{
		Id:          "playback-" + urlSign,
		Url:         playback.RawURL,
		UrlSign:     urlSign,
		CoverUrl:    "",
		Size:        float64(totalSize),
		Domain:      shared.GetTopLevelDomain(playback.RawURL),
		Classify:    "video",
		Suffix:      ".mp4",
		Status:      shared.DownloadStatusReady,
		SavePath:    "",
		DecodeKey:   "",
		Description: "",
		ContentType: "video/mp4",
		OtherData: map[string]string{
			"wx_capture_type":           "playback",
			"wx_role":                   "playback",
			"wx_match_status":           "playback_stream_fallback",
			"wx_match_score":            "1000",
			"wx_playback_url":           playback.RawURL,
			"wx_playback_range":         playback.RangeHeader,
			"wx_playback_content_range": playback.ContentRange,
			"wx_candidate_order":        strconv.FormatInt(r.wxCandidateSeq.Add(1), 10),
		},
	}
	if playback.ContentLength > 0 {
		mediaInfo.OtherData["wx_playback_bytes"] = strconv.FormatInt(playback.ContentLength, 10)
	}

	if locked := r.lockedWxTarget(); locked != "" && locked != mediaInfo.UrlSign {
		r.wxCandidates.Range(func(_, value interface{}) bool {
			item, ok := value.(shared.MediaInfo)
			if !ok || item.UrlSign != locked || item.OtherData["wx_role"] != "playback" {
				return true
			}
			item = cloneMediaInfoForUpdate(item)
			item.OtherData["wx_role"] = "candidate"
			item.OtherData["wx_match_status"] = "playback_replaced"
			r.wxCandidates.Store(item.UrlSign, item)
			if httpServerOnce != nil {
				httpServerOnce.send("resourceUpdated", item)
			}
			return false
		})
	}

	r.setWxTarget(mediaInfo.UrlSign)
	r.wxCandidates.Store(mediaInfo.UrlSign, mediaInfo)
	httpServerOnce.send("newResources", mediaInfo)
	globalLogger.Info().Str("url_sign", urlSign).Int64("bytes", playback.ContentLength).Int64("total", totalSize).Msg("wx playback fallback resource recorded")
	return true
}

func (r *Resource) shouldRecordPlaybackFallback(playback wxPlaybackRecord, totalSize int64) bool {
	return r.playbackFallbackRejectReason(playback, totalSize) == ""
}

func (r *Resource) playbackFallbackRejectReason(playback wxPlaybackRecord, totalSize int64) string {
	if !strings.Contains(playback.RawURL, "encfilekey=") {
		return "missing_encfilekey"
	}
	const minVideoBytes = 1024 * 1024
	if totalSize < minVideoBytes {
		return "too_small_or_unknown_total"
	}
	return ""
}

func (r *Resource) playbackURLSign(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return shared.Md5(rawURL)
	}
	query := parsed.Query()
	encfilekey := query.Get("encfilekey")
	if encfilekey == "" {
		return shared.Md5(rawURL)
	}
	return shared.Md5(parsed.Hostname() + "|" + parsed.Path + "|" + encfilekey)
}

func (r *Resource) playbackTotalSize(playback wxPlaybackRecord) int64 {
	if total := r.parseContentRangeTotal(playback.ContentRange); total > 0 {
		return total
	}
	return playback.ContentLength
}

func (r *Resource) parseContentRangeTotal(contentRange string) int64 {
	contentRange = strings.TrimSpace(contentRange)
	if contentRange == "" {
		return 0
	}
	parts := strings.Split(contentRange, "/")
	if len(parts) != 2 {
		return 0
	}
	totalPart := strings.TrimSpace(parts[1])
	if totalPart == "" || totalPart == "*" {
		return 0
	}
	total, err := strconv.ParseInt(totalPart, 10, 64)
	if err != nil {
		return 0
	}
	return total
}

func (r *Resource) wxCandidateCount() int {
	count := 0
	r.wxCandidates.Range(func(_, _ interface{}) bool {
		count++
		return true
	})
	return count
}

func (r *Resource) selectWxTarget(playback wxPlaybackRecord) bool {
	r.wxCandidatesMux.Lock()
	defer r.wxCandidatesMux.Unlock()
	return r.selectWxTargetLocked(playback)
}

func (r *Resource) selectWxTargetLocked(playback wxPlaybackRecord) bool {
	var best shared.MediaInfo
	bestScore := -1
	bestOrder := int64(1<<63 - 1)

	r.wxCandidates.Range(func(_, value interface{}) bool {
		mediaInfo, ok := value.(shared.MediaInfo)
		if !ok || mediaInfo.Url == "" {
			return true
		}
		score := r.wxMediaMatchScore(mediaInfo.Url, playback.RawURL)
		if score < 0 {
			return true
		}
		order, _ := strconv.ParseInt(mediaInfo.OtherData["wx_candidate_order"], 10, 64)
		if order == 0 {
			order = bestOrder
		}
		if score > bestScore || (score == bestScore && order < bestOrder) {
			best = cloneMediaInfoForUpdate(mediaInfo)
			bestScore = score
			bestOrder = order
		}
		return true
	})

	if bestScore < 0 {
		return false
	}

	if locked := r.lockedWxTarget(); locked != "" && locked != best.UrlSign {
		if !r.canSwitchWxTarget(locked, best, playback) {
			return false
		}
	}

	r.setWxTarget(best.UrlSign)

	r.wxCandidates.Range(func(_, value interface{}) bool {
		mediaInfo, ok := value.(shared.MediaInfo)
		if !ok || mediaInfo.UrlSign == best.UrlSign {
			return true
		}
		if mediaInfo.OtherData["wx_role"] == "playback" {
			mediaInfo = cloneMediaInfoForUpdate(mediaInfo)
			mediaInfo.OtherData["wx_role"] = "candidate"
			mediaInfo.OtherData["wx_match_status"] = "playback_replaced"
			r.wxCandidates.Store(mediaInfo.UrlSign, mediaInfo)
			if httpServerOnce != nil {
				httpServerOnce.send("resourceUpdated", mediaInfo)
			}
		}
		return true
	})

	r.markWxTarget(best, playback, bestScore)
	return true
}

func (r *Resource) canSwitchWxTarget(lockedSign string, mediaInfo shared.MediaInfo, playback wxPlaybackRecord) bool {
	if mediaInfo.OtherData["wx_capture_type"] == "2" {
		return true
	}
	if lockedValue, ok := r.wxCandidates.Load(lockedSign); ok {
		if locked, ok := lockedValue.(shared.MediaInfo); ok {
			if locked.OtherData["wx_match_status"] == "playback_stream_fallback" {
				return true
			}
			return r.wxMediaMatchScore(locked.Url, playback.RawURL) < 0
		}
	}
	return true
}

func (r *Resource) lockedWxTarget() string {
	r.wxTargetMux.RLock()
	defer r.wxTargetMux.RUnlock()
	return r.wxTargetSign
}

func (r *Resource) setWxTarget(urlSign string) {
	r.wxTargetMux.Lock()
	defer r.wxTargetMux.Unlock()
	r.wxTargetSign = urlSign
}

func (r *Resource) markWxTarget(mediaInfo shared.MediaInfo, playback wxPlaybackRecord, score int) {
	mediaInfo = cloneMediaInfoForUpdate(mediaInfo)
	if mediaInfo.OtherData == nil {
		mediaInfo.OtherData = map[string]string{}
	}
	r.setWxIdentity(mediaInfo)
	r.setWxApiParams(mediaInfo)
	mediaInfo.OtherData["wx_role"] = "playback"
	mediaInfo.OtherData["wx_match_status"] = "playback_matched"
	mediaInfo.OtherData["wx_match_score"] = strconv.Itoa(score)
	mediaInfo.OtherData["wx_playback_url"] = playback.RawURL
	mediaInfo.OtherData["wx_playback_range"] = playback.RangeHeader
	if playback.ContentLength > 0 {
		mediaInfo.OtherData["wx_playback_bytes"] = strconv.FormatInt(playback.ContentLength, 10)
	}
	r.wxCandidates.Store(mediaInfo.UrlSign, mediaInfo)
	if httpServerOnce != nil {
		if r.exactPlaybackOnly() {
			httpServerOnce.send("newResources", mediaInfo)
		} else {
			httpServerOnce.send("resourceUpdated", mediaInfo)
		}
	}
	r.markSameIdentityCandidates(mediaInfo)
}

func (r *Resource) markSameIdentityCandidates(target shared.MediaInfo) {
	identity := target.OtherData["wx_identity_id"]
	if identity == "" {
		return
	}
	r.wxCandidates.Range(func(_, value interface{}) bool {
		mediaInfo, ok := value.(shared.MediaInfo)
		if !ok || mediaInfo.UrlSign == target.UrlSign {
			return true
		}
		mediaInfo = cloneMediaInfoForUpdate(mediaInfo)
		r.setWxIdentity(mediaInfo)
		r.setWxApiParams(mediaInfo)
		if mediaInfo.OtherData["wx_identity_id"] != identity {
			return true
		}
		mediaInfo.OtherData["wx_duplicate_of"] = target.UrlSign
		mediaInfo.OtherData["wx_match_status"] = "same_identity_as_playback"
		if mediaInfo.OtherData["wx_role"] != "detail" {
			mediaInfo.OtherData["wx_role"] = "duplicate"
		}
		r.wxCandidates.Store(mediaInfo.UrlSign, mediaInfo)
		if !r.exactPlaybackOnly() && httpServerOnce != nil {
			httpServerOnce.send("resourceUpdated", mediaInfo)
		}
		return true
	})
}

func (r *Resource) exactPlaybackOnly() bool {
	return globalConfig != nil && globalConfig.ExactPlaybackOnly
}

func (r *Resource) wxMediaURLMatch(candidateURL, playbackURL string) bool {
	return r.wxMediaMatchScore(candidateURL, playbackURL) >= 0
}

func (r *Resource) wxMediaMatchScore(candidateURL, playbackURL string) int {
	candidate, err1 := url.Parse(candidateURL)
	playback, err2 := url.Parse(playbackURL)
	if err1 != nil || err2 != nil {
		if candidateURL == playbackURL {
			return 1000
		}
		return -1
	}
	if candidate.Hostname() != "" && playback.Hostname() != "" && candidate.Hostname() != playback.Hostname() {
		return -1
	}
	if candidate.Path != "" && playback.Path != "" && candidate.Path != playback.Path &&
		!strings.HasSuffix(candidate.Path, playback.Path) &&
		!strings.HasSuffix(playback.Path, candidate.Path) {
		return -1
	}

	cq := candidate.Query()
	pq := playback.Query()
	score := 0

	if candidateURL == playbackURL {
		score += 1000
	}
	score += r.queryValueScore(cq.Get("encfilekey"), pq.Get("encfilekey"), 500, 250)
	score += r.queryValueScore(cq.Get("token"), pq.Get("token"), 300, 120)
	if score <= 0 {
		return -1
	}
	return score
}

func (r *Resource) queryValueScore(candidateValue, playbackValue string, exactScore, containsScore int) int {
	if candidateValue == "" || playbackValue == "" {
		return 0
	}
	if candidateValue == playbackValue {
		return exactScore
	}
	if strings.Contains(candidateValue, playbackValue) || strings.Contains(playbackValue, candidateValue) {
		return containsScore
	}
	return 0
}
