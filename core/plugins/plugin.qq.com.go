package plugins

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/elazarl/goproxy"
	gonanoid "github.com/matoous/go-nanoid/v2"
	"io"
	"net/http"
	"regexp"
	"res-downloader/core/shared"
	"strconv"
	"strings"
)

var qqMediaRegex = regexp.MustCompile(`get\s*media\(\)\{`)
var qqCommentRegex = regexp.MustCompile(`async\s*finderGetCommentDetail\((\w+)\)\s*\{return(.*?)\s*}\s*async`)

type QqPlugin struct {
	bridge *shared.Bridge
}

func (p *QqPlugin) SetBridge(bridge *shared.Bridge) {
	p.bridge = bridge
}

func (p *QqPlugin) Domains() []string {
	return []string{"qq.com"}
}

func (p *QqPlugin) OnRequest(r *http.Request, ctx *goproxy.ProxyCtx) (*http.Request, *http.Response) {
	if strings.Contains(r.Host, "qq.com") && strings.Contains(r.URL.Path, "/res-downloader/wechat") {
		if r.URL.Query().Get("type") == "1" || r.URL.Query().Get("type") == "2" {
			return p.handleWechatRequest(r, ctx)
		}
		return r, p.buildEmptyResponse(r)
	}

	return nil, nil
}

func (p *QqPlugin) OnResponse(resp *http.Response, ctx *goproxy.ProxyCtx) *http.Response {
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		return nil
	}

	host := resp.Request.Host
	Path := resp.Request.URL.Path

	classify, _ := p.bridge.TypeSuffix(resp.Header.Get("Content-Type"))
	if strings.HasSuffix(host, "finder.video.qq.com") && (classify == "video" || strings.Contains(Path, "/stodownload")) {
		if strings.Contains(resp.Request.Header.Get("Origin"), "mp.weixin.qq.com") {
			return nil
		}
		p.bridge.RecordPlayback(
			p.requestURL(resp.Request),
			resp.ContentLength,
			resp.Request.Header.Get("Range"),
			resp.Header.Get("Content-Range"),
		)
		return resp
	}

	if probed := p.probeWxNonceResponse(resp); probed != nil {
		resp = probed
	}

	if strings.HasSuffix(host, "channels.weixin.qq.com") &&
		(strings.Contains(Path, "/web/pages/feed") || strings.Contains(Path, "/web/pages/home")) {
		return p.replaceWxJsContent(resp, ".js\"", ".js?v="+p.v()+"\"")
	}

	if strings.HasSuffix(host, "res.wx.qq.com") {
		respTemp := resp
		is := false
		if strings.HasSuffix(respTemp.Request.URL.RequestURI(), ".js?v="+p.v()) {
			respTemp = p.replaceWxJsContent(respTemp, ".js\"", ".js?v="+p.v()+"\"")
			is = true
		}

		if strings.Contains(Path, "web/web-finder/res/js/virtual_svg-icons-register.publish") {
			body, err := io.ReadAll(respTemp.Body)
			if err != nil {
				return respTemp
			}
			bodyStr := string(body)
			newBody := qqMediaRegex.
				ReplaceAllString(bodyStr, `
							get media(){
								if(this.objectDesc){
									var payload = {
									  objectDesc: this.objectDesc,
									  draftObjectId: this.draftObjectId,
									  objectId: this.objectId,
									  objectNonceId: this.objectNonceId,
									  nonceId: this.nonceId,
									  feedId: this.feedId,
									  username: this.username,
									  finderUsername: this.finderUsername,
									  nickname: this.nickname
									};
									fetch("https://wxapp.tc.qq.com/res-downloader/wechat?type=1", {
									  method: "POST",
									  mode: "no-cors",
									  body: JSON.stringify(payload),
									});
								};
			
			`)

			newBody = qqCommentRegex.
				ReplaceAllString(newBody, `
							async finderGetCommentDetail($1) {
								var res = await$2;
								if (res?.data?.object?.objectDesc) {
									var object = res.data.object;
									var payload = {
									  objectDesc: object.objectDesc,
									  draftObjectId: object.draftObjectId,
									  objectId: object.objectId,
									  objectNonceId: object.objectNonceId,
									  nonceId: object.nonceId,
									  feedId: object.feedId,
									  username: object.username,
									  finderUsername: object.finderUsername,
									  nickname: object.nickname,
									  detailRequest: $1
									};
									fetch("https://wxapp.tc.qq.com/res-downloader/wechat?type=2", {
									  method: "POST",
									  mode: "no-cors",
									  body: JSON.stringify(payload),
									});
								}
								return res;
							}async
			`)
			newBodyBytes := []byte(newBody)
			respTemp.Body = io.NopCloser(bytes.NewBuffer(newBodyBytes))
			respTemp.ContentLength = int64(len(newBodyBytes))
			respTemp.Header.Set("Content-Length", fmt.Sprintf("%d", len(newBodyBytes)))
			return respTemp
		}
		if is {
			return respTemp
		}
	}

	return nil
}

func (p *QqPlugin) requestURL(r *http.Request) string {
	if r.URL.IsAbs() {
		return r.URL.String()
	}
	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
	}
	return scheme + "://" + r.Host + r.URL.RequestURI()
}

func (p *QqPlugin) probeWxNonceResponse(resp *http.Response) *http.Response {
	if resp == nil || resp.Body == nil || resp.Request == nil {
		return nil
	}
	host := resp.Request.Host
	path := resp.Request.URL.Path
	if !strings.HasSuffix(host, "channels.weixin.qq.com") || !strings.Contains(strings.ToLower(path), "finder") {
		return nil
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(contentType, "json") && !strings.Contains(contentType, "text") {
		return nil
	}
	if resp.ContentLength > 0 && resp.ContentLength > 1024*1024 {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp
	}
	resp.Body = io.NopCloser(bytes.NewBuffer(body))
	bodyText := string(body)
	lowerBody := strings.ToLower(bodyText)
	keywords := []string{"objectnonceid", "object_nonce_id", "nonceid", "nonce_id", "\"nid\"", "\"oid\""}
	matched := ""
	for _, keyword := range keywords {
		if strings.Contains(lowerBody, keyword) {
			matched = keyword
			break
		}
	}
	if matched == "" {
		return resp
	}

	p.bridge.Send("wxNonceProbe", map[string]interface{}{
		"path":    path,
		"query":   resp.Request.URL.RawQuery,
		"keyword": matched,
		"snippet": p.debugSnippet(bodyText, matched),
	})
	return resp
}

func (p *QqPlugin) debugSnippet(bodyText, keyword string) string {
	lowerBody := strings.ToLower(bodyText)
	index := strings.Index(lowerBody, strings.ToLower(keyword))
	if index < 0 {
		return ""
	}
	start := index - 220
	if start < 0 {
		start = 0
	}
	end := index + 360
	if end > len(bodyText) {
		end = len(bodyText)
	}
	return bodyText[start:end]
}

func (p *QqPlugin) handleWechatRequest(r *http.Request, ctx *goproxy.ProxyCtx) (*http.Request, *http.Response) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return r, p.buildEmptyResponse(r)
	}

	go p.handleMedia(body, r.URL.Query().Get("type"))

	return r, p.buildEmptyResponse(r)
}

func (p *QqPlugin) handleMedia(body []byte, captureType string) {
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return
	}

	objectDesc := result
	hasNestedObjectDesc := false
	if nestedObjectDesc, ok := result["objectDesc"].(map[string]interface{}); ok {
		objectDesc = nestedObjectDesc
		hasNestedObjectDesc = true
	}

	mediaArr, ok := objectDesc["media"].([]interface{})
	if !ok || len(mediaArr) == 0 {
		return
	}

	firstMedia, ok := mediaArr[0].(map[string]interface{})
	if !ok {
		return
	}

	rawUrl, ok := firstMedia["url"].(string)
	if !ok || rawUrl == "" {
		return
	}
	if urlToken, ok := firstMedia["urlToken"].(string); ok {
		rawUrl += urlToken
	}

	urlSign := shared.Md5(rawUrl)
	if p.bridge.MediaIsMarked(urlSign) {
		return
	}

	id, err := gonanoid.New()
	if err != nil {
		id = urlSign
	}

	res := shared.MediaInfo{
		Id:        id,
		Url:       rawUrl,
		UrlSign:   urlSign,
		CoverUrl:  "",
		Size:      0,
		Domain:    shared.GetTopLevelDomain(rawUrl),
		Classify:  "video",
		Suffix:    ".mp4",
		Status:    shared.DownloadStatusReady,
		SavePath:  "",
		DecodeKey: "",
		OtherData: map[string]string{
			"wx_capture_type": captureType,
		},
		Description: "",
		ContentType: "video/mp4",
	}

	p.copyObjectDebugFields(result, res.OtherData, "object")
	if hasNestedObjectDesc {
		p.copyObjectDebugFields(objectDesc, res.OtherData, "object_desc")
	}
	p.copyObjectDebugFields(firstMedia, res.OtherData, "media")
	p.copyNestedDebugFields(result, res.OtherData, "object")
	p.copyNestedIdentityFields(result, res.OtherData, "object")

	if mediaType, ok := firstMedia["mediaType"].(float64); ok && mediaType == 9 {
		res.Classify = "image"
		res.Suffix = ".png"
		res.ContentType = "image/png"
	}

	isAll, _ := p.bridge.GetResType("all")
	isImage, _ := p.bridge.GetResType("image")
	if res.Classify == "image" && !isImage && !isAll {
		return
	}

	isVideo, _ := p.bridge.GetResType("video")
	if res.Classify == "video" && !isVideo && !isAll {
		return
	}

	switch size := firstMedia["fileSize"].(type) {
	case float64:
		res.Size = size
	case string:
		if value, err := strconv.ParseFloat(size, 64); err == nil {
			res.Size = value
		}
	}

	if coverUrl, ok := firstMedia["coverUrl"].(string); ok {
		res.CoverUrl = coverUrl
	}

	if decodeKey, ok := firstMedia["decodeKey"].(string); ok {
		res.DecodeKey = decodeKey
	}

	if desc, ok := objectDesc["description"].(string); ok {
		res.Description = desc
	}

	if spec, ok := firstMedia["spec"].([]interface{}); ok {
		var fileFormats []string
		for _, item := range spec {
			if m, ok := item.(map[string]interface{}); ok {
				if format, ok := m["fileFormat"].(string); ok {
					fileFormats = append(fileFormats, format)
				}
			}
		}
		res.OtherData["wx_file_formats"] = strings.Join(fileFormats, "#")
	}

	res = p.bridge.RecordCandidate(res)
	p.bridge.MarkMedia(urlSign)

	if p.exactPlaybackOnly() && res.OtherData["wx_role"] != "playback" {
		return
	}

	go func(res shared.MediaInfo) {
		p.bridge.Send("newResources", res)
	}(res)
}

func (p *QqPlugin) exactPlaybackOnly() bool {
	if p.bridge == nil || p.bridge.GetConfig == nil {
		return false
	}
	value, ok := p.bridge.GetConfig("ExactPlaybackOnly").(bool)
	return ok && value
}

func (p *QqPlugin) copyObjectDebugFields(src map[string]interface{}, dst map[string]string, prefix string) {
	keys := []string{
		"id",
		"object_id",
		"objectId",
		"objectID",
		"draftObjectId",
		"draft_object_id",
		"objectNonceId",
		"objectNonceID",
		"object_nonce_id",
		"objectNonce",
		"nonceId",
		"nonceID",
		"nonce_id",
		"nonce",
		"nid",
		"feedId",
		"exportId",
		"feed_id",
		"export_id",
		"username",
		"nickname",
		"finderUsername",
		"finderUserName",
		"userName",
		"wxUsername",
		"avatarUrl",
		"headUrl",
		"mediaType",
		"url",
		"urlToken",
	}
	for _, key := range keys {
		if value, ok := src[key]; ok {
			dst["wx_"+prefix+"_"+key] = fmt.Sprint(value)
		}
	}
}

func (p *QqPlugin) copyNestedDebugFields(src map[string]interface{}, dst map[string]string, prefix string) {
	fields := make([]string, 0, 40)
	p.walkDebugFields(src, nil, &fields, 0)
	dst["wx_"+prefix+"_debug_fields"] = strings.Join(fields, "\n")
	keys := make([]string, 0, len(src))
	for key := range src {
		keys = append(keys, key)
	}
	dst["wx_"+prefix+"_debug_keys"] = strings.Join(keys, ",")
}

func (p *QqPlugin) copyNestedIdentityFields(src map[string]interface{}, dst map[string]string, prefix string) {
	p.walkNestedIdentityFields(src, nil, dst, prefix, 0)
}

func (p *QqPlugin) walkNestedIdentityFields(value interface{}, path []string, dst map[string]string, prefix string, depth int) {
	if depth > 4 {
		return
	}
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, child := range typed {
			p.walkNestedIdentityFields(child, append(path, key), dst, prefix, depth+1)
		}
	case []interface{}:
		for index, child := range typed {
			if index >= 1 {
				return
			}
			p.walkNestedIdentityFields(child, append(path, strconv.Itoa(index)), dst, prefix, depth+1)
		}
	case string:
		p.storeNestedIdentityField(path, typed, dst, prefix)
	case float64:
		p.storeNestedIdentityField(path, fmt.Sprint(int64(typed)), dst, prefix)
	}
}

func (p *QqPlugin) storeNestedIdentityField(path []string, value string, dst map[string]string, prefix string) {
	if len(path) == 0 || value == "" {
		return
	}
	key := path[len(path)-1]
	field := p.normalizedIdentityField(key)
	if field == "" {
		return
	}
	dstKey := "wx_" + prefix + "_nested_" + field
	if dst[dstKey] == "" {
		dst[dstKey] = value
	}
}

func (p *QqPlugin) normalizedIdentityField(key string) string {
	switch key {
	case "draftObjectId", "draft_object_id":
		return "draftObjectId"
	case "objectid", "objectId", "objectID", "object_id":
		return "objectId"
	case "objectnonceid", "objectNonceId", "objectNonceID", "object_nonce_id", "objectNonce", "nonceId", "nonceID", "nonce_id", "nonce", "nid":
		return "nonceId"
	case "feedId", "feed_id", "exportId", "export_id":
		return "feedId"
	case "username", "finderUsername", "finderUserName", "userName", "wxUsername":
		return "username"
	case "nickname", "nickName":
		return "nickname"
	}
	return ""
}

func (p *QqPlugin) walkDebugFields(value interface{}, path []string, fields *[]string, depth int) {
	if depth > 4 || len(*fields) >= 30 {
		return
	}
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, child := range typed {
			p.walkDebugFields(child, append(path, key), fields, depth+1)
			if len(*fields) >= 80 {
				return
			}
		}
	case []interface{}:
		for index, child := range typed {
			if index >= 1 {
				return
			}
			p.walkDebugFields(child, append(path, strconv.Itoa(index)), fields, depth+1)
			if len(*fields) >= 30 {
				return
			}
		}
	case string:
		p.appendDebugField(path, typed, fields)
	case float64, bool:
		p.appendDebugField(path, fmt.Sprint(typed), fields)
	}
}

func (p *QqPlugin) appendDebugField(path []string, value string, fields *[]string) {
	if len(path) == 0 || value == "" || !p.isUsefulDebugPath(path) {
		return
	}
	if len(value) > 180 {
		value = value[:120] + "..."
	}
	*fields = append(*fields, strings.Join(path, ".")+"="+value)
}

func (p *QqPlugin) isUsefulDebugPath(path []string) bool {
	joined := strings.ToLower(strings.Join(path, "."))
	keywords := []string{"id", "user", "nick", "auth", "feed", "nonce", "object", "contact", "desc", "media", "publisher", "member", "finder"}
	for _, keyword := range keywords {
		if strings.Contains(joined, keyword) {
			return true
		}
	}
	return false
}

func (p *QqPlugin) buildEmptyResponse(r *http.Request) *http.Response {
	body := "The content does not exist"
	resp := &http.Response{
		Status:        http.StatusText(http.StatusOK),
		StatusCode:    http.StatusOK,
		Header:        make(http.Header),
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       r,
	}
	resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
	return resp
}

func (p *QqPlugin) replaceWxJsContent(resp *http.Response, old, new string) *http.Response {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp
	}
	bodyString := string(body)
	newBodyString := strings.ReplaceAll(bodyString, old, new)
	newBodyBytes := []byte(newBodyString)
	resp.Body = io.NopCloser(bytes.NewBuffer(newBodyBytes))
	resp.ContentLength = int64(len(newBodyBytes))
	resp.Header.Set("Content-Length", fmt.Sprintf("%d", len(newBodyBytes)))
	return resp
}

func (p *QqPlugin) v() string {
	return p.bridge.GetVersion()
}
