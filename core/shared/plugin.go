package shared

import (
	"github.com/elazarl/goproxy"
	"net/http"
)

type Bridge struct {
	GetVersion      func() string
	GetResType      func(key string) (bool, bool)
	TypeSuffix      func(mime string) (string, string)
	MediaIsMarked   func(key string) bool
	MarkMedia       func(key string)
	GetConfig       func(key string) interface{}
	Send            func(t string, data interface{})
	AutoDownload    func(mediaInfo MediaInfo)
	RecordCandidate func(mediaInfo MediaInfo) MediaInfo
	RecordPlayback  func(rawURL string, contentLength int64, rangeHeader string, contentRange string)
}

type Plugin interface {
	SetBridge(*Bridge)
	Domains() []string
	OnRequest(*http.Request, *goproxy.ProxyCtx) (*http.Request, *http.Response)
	OnResponse(*http.Response, *goproxy.ProxyCtx) *http.Response
}
