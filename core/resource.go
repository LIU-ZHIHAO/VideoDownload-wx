package core

import (
	"errors"
	"sync"
	"sync/atomic"
)

type WxFileDecodeResult struct {
	SavePath string
	Message  string
}

type Resource struct {
	mediaMark        sync.Map
	tasks            sync.Map
	wxCandidates     sync.Map
	wxDownloaded     sync.Map
	wxDuplicateMap   sync.Map
	wxPlaybacks      sync.Map
	wxCandidateSeq   atomic.Int64
	wxTargetMux      sync.RWMutex
	wxTargetSign     string
	wxCandidatesMux  sync.Mutex
	resType          map[string]bool
	resTypeMux       sync.RWMutex
}

func initResource() *Resource {
	if resourceOnce == nil {
		resourceOnce = &Resource{}
		resourceOnce.resType = resourceOnce.buildResType(globalConfig.MimeMap)
	}
	return resourceOnce
}

func (r *Resource) buildResType(mime map[string]MimeInfo) map[string]bool {
	t := map[string]bool{
		"all": true,
	}

	for _, item := range mime {
		if _, ok := t[item.Type]; !ok {
			t[item.Type] = true
		}
	}

	return t
}

func (r *Resource) mediaIsMarked(key string) bool {
	_, loaded := r.mediaMark.Load(key)
	return loaded
}

func (r *Resource) markMedia(key string) {
	r.mediaMark.Store(key, true)
}

func (r *Resource) getResType(key string) (bool, bool) {
	r.resTypeMux.RLock()
	value, ok := r.resType[key]
	r.resTypeMux.RUnlock()
	return value, ok
}

func (r *Resource) setResType(n []string) {
	r.resTypeMux.Lock()
	for key := range r.resType {
		r.resType[key] = false
	}

	for _, value := range n {
		if _, ok := r.resType[value]; ok {
			r.resType[value] = true
		}
	}
	r.resTypeMux.Unlock()
}

func (r *Resource) clear() {
	r.mediaMark.Clear()
	r.wxCandidates.Clear()
	r.wxDownloaded.Clear()
	r.wxDuplicateMap.Clear()
	r.wxPlaybacks.Clear()
	r.wxCandidateSeq.Store(0)
	r.wxTargetMux.Lock()
	r.wxTargetSign = ""
	r.wxTargetMux.Unlock()
}

func (r *Resource) delete(sign string) {
	r.mediaMark.Delete(sign)
}

func (r *Resource) cancel(id string) error {
	if d, ok := r.tasks.Load(id); ok {
		d.(*FileDownloader).Cancel()
		r.tasks.Delete(id)
		return nil
	}
	return errors.New("task not found")
}
