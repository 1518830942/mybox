package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/local/mybox/internal/service/todo"
)

// pluginVM hosts one isolated pure-Go Goja JavaScript runtime per plugin.
type pluginVM struct {
	mu       sync.Mutex
	pluginID string
	vm       *goja.Runtime
	onEnter  goja.Callable
	onAction goja.Callable
	onSearch goja.Callable
	onInput  goja.Callable
}

// EnterPlugin loads (if needed) the plugin's Goja JS runtime, invokes onPluginEnter,
// and returns the latest rendered declarative PluginView.
func (s *Service) EnterPlugin(pluginID, featureCode, payload string) (PluginView, error) {
	pvm, err := s.ensureVM(pluginID)
	if err != nil {
		return PluginView{}, err
	}

	pvm.mu.Lock()
	if pvm.onEnter != nil {
		arg := pvm.vm.ToValue(map[string]any{
			"code":    featureCode,
			"type":    "text",
			"payload": payload,
		})
		if _, err := pvm.onEnter(goja.Undefined(), arg); err != nil {
			pvm.mu.Unlock()
			return PluginView{}, fmt.Errorf("插件 onPluginEnter 执行失败：%w", err)
		}
	}
	pvm.mu.Unlock()

	return s.GetPluginView(pluginID), nil
}

// DispatchAction invokes the plugin's onAction({ actionId, itemId, value }) callback.
func (s *Service) DispatchAction(pluginID, actionID, itemID, value string) (PluginView, error) {
	pvm, err := s.ensureVM(pluginID)
	if err != nil {
		return PluginView{}, err
	}

	pvm.mu.Lock()
	if pvm.onAction != nil {
		arg := pvm.vm.ToValue(map[string]any{
			"actionId": actionID,
			"itemId":   itemID,
			"value":    value,
		})
		if _, err := pvm.onAction(goja.Undefined(), arg); err != nil {
			pvm.mu.Unlock()
			return PluginView{}, fmt.Errorf("插件操作失败：%w", err)
		}
	}
	pvm.mu.Unlock()

	return s.GetPluginView(pluginID), nil
}

// DispatchSearch invokes the plugin's onSearch(query) callback.
func (s *Service) DispatchSearch(pluginID, query string) (PluginView, error) {
	pvm, err := s.ensureVM(pluginID)
	if err != nil {
		return PluginView{}, err
	}

	pvm.mu.Lock()
	if pvm.onSearch != nil {
		if _, err := pvm.onSearch(goja.Undefined(), pvm.vm.ToValue(query)); err != nil {
			pvm.mu.Unlock()
			return PluginView{}, fmt.Errorf("插件搜索失败：%w", err)
		}
	}
	pvm.mu.Unlock()

	return s.GetPluginView(pluginID), nil
}

// DispatchInput invokes the plugin's onInput(value) callback (used by native editor/floating editor).
func (s *Service) DispatchInput(pluginID, value string) (PluginView, error) {
	pvm, err := s.ensureVM(pluginID)
	if err != nil {
		return PluginView{}, err
	}

	pvm.mu.Lock()
	if pvm.onInput != nil {
		if _, err := pvm.onInput(goja.Undefined(), pvm.vm.ToValue(value)); err != nil {
			pvm.mu.Unlock()
			return PluginView{}, fmt.Errorf("插件输入处理失败：%w", err)
		}
	}
	pvm.mu.Unlock()

	return s.GetPluginView(pluginID), nil
}

// GetPluginView returns the most recent declarative view emitted by pluginID.
func (s *Service) GetPluginView(pluginID string) PluginView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.views[pluginID]
}

func (s *Service) ensureVM(pluginID string) (*pluginVM, error) {
	s.mu.RLock()
	if existing, ok := s.vms[pluginID]; ok {
		lp := s.plugins[pluginID]
		s.mu.RUnlock()
		if lp == nil || !lp.enabled {
			return nil, fmt.Errorf("插件 %q 未启用", pluginID)
		}
		return existing, nil
	}
	lp, ok := s.plugins[pluginID]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("未知插件：%s", pluginID)
	}
	if !lp.enabled {
		return nil, fmt.Errorf("插件「%s」已停用", lp.info.Name)
	}

	var fsys fs.FS
	if lp.embedFS != nil {
		fsys = lp.embedFS
	} else {
		fsys = os.DirFS(lp.dirPath)
	}
	src, err := fs.ReadFile(fsys, lp.info.Main)
	if err != nil {
		return nil, fmt.Errorf("读取插件脚本失败：%w", err)
	}

	pvm := &pluginVM{
		pluginID: pluginID,
		vm:       goja.New(),
	}
	s.installSDK(pvm)

	pvm.mu.Lock()
	_, runErr := pvm.vm.RunString(string(src))
	pvm.mu.Unlock()
	if runErr != nil {
		return nil, fmt.Errorf("加载插件「%s」JS 失败：%w", lp.info.Name, runErr)
	}

	s.mu.Lock()
	s.vms[pluginID] = pvm
	s.mu.Unlock()
	return pvm, nil
}

func (s *Service) installSDK(pvm *pluginVM) {
	vm := pvm.vm
	pid := pvm.pluginID

	throwErr := func(err error) {
		panic(vm.NewGoError(err))
	}

	sdk := vm.NewObject()

	_ = sdk.Set("onPluginEnter", func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			pvm.onEnter = fn
		}
		return goja.Undefined()
	})
	_ = sdk.Set("onAction", func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			pvm.onAction = fn
		}
		return goja.Undefined()
	})
	_ = sdk.Set("onSearch", func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			pvm.onSearch = fn
		}
		return goja.Undefined()
	})
	_ = sdk.Set("onInput", func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			pvm.onInput = fn
		}
		return goja.Undefined()
	})

	_ = sdk.Set("render", func(call goja.FunctionCall) goja.Value {
		view := decodePluginView(vm, call.Argument(0))
		s.mu.Lock()
		s.views[pid] = view
		cb := s.onViewChange
		s.mu.Unlock()
		if cb != nil {
			cb(pid, view)
		}
		return goja.Undefined()
	})

	// Isolated synchronous SQLite KV storage (uTools-compatible dbStorage API).
	dbStorage := vm.NewObject()
	_ = dbStorage.Set("getItem", func(call goja.FunctionCall) goja.Value {
		key := call.Argument(0).String()
		v, err := s.StorageGet(pid, key)
		if err != nil {
			throwErr(err)
		}
		if v == "" {
			return goja.Null()
		}
		return vm.ToValue(v)
	})
	_ = dbStorage.Set("setItem", func(call goja.FunctionCall) goja.Value {
		key := call.Argument(0).String()
		valArg := call.Argument(1)
		var val string
		if sVal, ok := valArg.Export().(string); ok {
			val = sVal
		} else {
			b, err := json.Marshal(valArg.Export())
			if err != nil {
				throwErr(err)
			}
			val = string(b)
		}
		if err := s.StorageSet(pid, key, val); err != nil {
			throwErr(err)
		}
		return goja.Undefined()
	})
	_ = dbStorage.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		if err := s.StorageRemove(pid, call.Argument(0).String()); err != nil {
			throwErr(err)
		}
		return goja.Undefined()
	})
	_ = sdk.Set("dbStorage", dbStorage)

	// Domain-allowlisted HTTP client (with redirect SSRF guard & CN-direct routing).
	_ = sdk.Set("httpRequest", func(call goja.FunctionCall) goja.Value {
		raw, err := json.Marshal(call.Argument(0).Export())
		if err != nil {
			throwErr(err)
		}
		var req HTTPRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			throwErr(err)
		}
		resp, err := s.PluginHTTPRequest(pid, req)
		if err != nil {
			throwErr(err)
		}
		return vm.ToValue(map[string]any{
			"status":  resp.Status,
			"headers": resp.Headers,
			"body":    resp.Body,
		})
	})

	_ = sdk.Set("md5", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(md5Hex(call.Argument(0).String()))
	})
	_ = sdk.Set("biliAudioUrl", func(call goja.FunctionCall) goja.Value {
		bvid := strings.TrimSpace(call.Argument(0).String())
		var cid int64
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			cid = call.Argument(1).ToInteger()
		}
		return vm.ToValue(s.BiliAudioURL(bvid, cid))
	})
	_ = sdk.Set("biliCoverUrl", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(s.BiliCoverURL(call.Argument(0).String()))
	})

	_ = sdk.Set("addTodo", func(call goja.FunctionCall) goja.Value {
		raw, err := json.Marshal(call.Argument(0).Export())
		if err != nil {
			throwErr(err)
		}
		var req todo.QuickAddRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			throwErr(err)
		}
		created, err := s.PluginAddTodo(pid, req)
		if err != nil {
			throwErr(err)
		}
		return vm.ToValue(created)
	})

	_ = sdk.Set("openExternal", func(call goja.FunctionCall) goja.Value {
		if err := s.OpenExternalURL(call.Argument(0).String()); err != nil {
			throwErr(err)
		}
		return goja.Undefined()
	})
	_ = sdk.Set("shellOpenExternal", sdk.Get("openExternal"))

	_ = sdk.Set("openFloating", func(call goja.FunctionCall) goja.Value {
		raw, err := json.Marshal(call.Argument(0).Export())
		if err != nil {
			throwErr(err)
		}
		var opts FloatingWindowOptions
		if err := json.Unmarshal(raw, &opts); err != nil {
			throwErr(err)
		}
		st, err := s.CreateFloatingWindow(pid, opts)
		if err != nil {
			throwErr(err)
		}
		return vm.ToValue(st)
	})
	_ = sdk.Set("closeFloating", func(call goja.FunctionCall) goja.Value {
		if err := s.CloseFloatingWindow(call.Argument(0).String()); err != nil {
			throwErr(err)
		}
		return goja.Undefined()
	})

	// Shared native mini music player controller exposed to permitted audio plugins.
	musicObj := vm.NewObject()
	_ = musicObj.Set("play", func(call goja.FunctionCall) goja.Value {
		if err := s.requirePermission(pid, "audio"); err != nil {
			throwErr(err)
		}
		raw, err := json.Marshal(call.Argument(0).Export())
		if err != nil {
			throwErr(err)
		}
		var st MusicState
		if err := json.Unmarshal(raw, &st); err != nil {
			throwErr(err)
		}
		st.Playing = true
		s.UpdateMusicState(st, true)
		return goja.Undefined()
	})
	_ = musicObj.Set("sync", func(call goja.FunctionCall) goja.Value {
		if err := s.requirePermission(pid, "audio"); err != nil {
			throwErr(err)
		}
		raw, err := json.Marshal(call.Argument(0).Export())
		if err != nil {
			throwErr(err)
		}
		var st MusicState
		if err := json.Unmarshal(raw, &st); err != nil {
			throwErr(err)
		}
		s.UpdateMusicState(st, false)
		return goja.Undefined()
	})
	_ = musicObj.Set("getState", func(call goja.FunctionCall) goja.Value {
		st := s.GetMusicState()
		b, _ := json.Marshal(st)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return vm.ToValue(m)
	})
	_ = sdk.Set("music", musicObj)

	_ = vm.Set("utools", sdk)
	_ = vm.Set("mybox", sdk)
}

// Helper for Go callers validating non-empty text.
var errEmptyPluginScript = errors.New("empty plugin script")

// decodePluginView translates a Goja JS object straight into PluginView without intermediate JSON round-trips.
func decodePluginView(vm *goja.Runtime, v goja.Value) PluginView {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return PluginView{}
	}
	obj := v.ToObject(vm)
	if obj == nil {
		return PluginView{}
	}

	view := PluginView{
		Title:      gojaStr(obj, "title"),
		Status:     gojaStr(obj, "status"),
		EmptyTitle: gojaStr(obj, "emptyTitle"),
		EmptySub:   gojaStr(obj, "emptySub"),
		Actions:    decodePluginActions(vm, obj.Get("actions")),
	}

	if sv := obj.Get("search"); sv != nil && !goja.IsUndefined(sv) && !goja.IsNull(sv) {
		if so := sv.ToObject(vm); so != nil {
			view.Search = &PluginSearchBar{
				Placeholder: gojaStr(so, "placeholder"),
				Value:       gojaStr(so, "value"),
				ButtonLabel: gojaStr(so, "buttonLabel"),
				Chips:       decodeStringSlice(vm, so.Get("chips")),
			}
		}
	}
	if bv := obj.Get("banner"); bv != nil && !goja.IsUndefined(bv) && !goja.IsNull(bv) {
		if bo := bv.ToObject(vm); bo != nil {
			view.Banner = &PluginBanner{
				Text:        gojaStr(bo, "text"),
				ActionID:    gojaStr(bo, "actionId"),
				ActionLabel: gojaStr(bo, "actionLabel"),
			}
		}
	}
	if ev := obj.Get("editor"); ev != nil && !goja.IsUndefined(ev) && !goja.IsNull(ev) {
		if eo := ev.ToObject(vm); eo != nil {
			view.Editor = &PluginEditor{
				Value:       gojaStr(eo, "value"),
				Placeholder: gojaStr(eo, "placeholder"),
			}
		}
	}
	if iv := obj.Get("items"); iv != nil && !goja.IsUndefined(iv) && !goja.IsNull(iv) {
		if io := iv.ToObject(vm); io != nil {
			n := int(gojaLen(io))
			if n > 0 {
				items := make([]PluginListItem, 0, n)
				for i := 0; i < n; i++ {
					el := io.Get(gojaIdx(i))
					if el == nil || goja.IsUndefined(el) || goja.IsNull(el) {
						continue
					}
					eo := el.ToObject(vm)
					if eo == nil {
						continue
					}
					items = append(items, PluginListItem{
						ID:       gojaStr(eo, "id"),
						Title:    gojaStr(eo, "title"),
						Subtitle: gojaStr(eo, "subtitle"),
						Badge:    gojaStr(eo, "badge"),
						CoverURL: gojaStr(eo, "coverUrl"),
						Actions:  decodePluginActions(vm, eo.Get("actions")),
					})
				}
				view.Items = items
			}
		}
	}
	return view
}

func decodePluginActions(vm *goja.Runtime, v goja.Value) []PluginAction {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	arr := v.ToObject(vm)
	if arr == nil {
		return nil
	}
	n := int(gojaLen(arr))
	if n <= 0 {
		return nil
	}
	out := make([]PluginAction, 0, n)
	for i := 0; i < n; i++ {
		el := arr.Get(gojaIdx(i))
		if el == nil || goja.IsUndefined(el) || goja.IsNull(el) {
			continue
		}
		ao := el.ToObject(vm)
		if ao == nil {
			continue
		}
		out = append(out, PluginAction{
			ID:      gojaStr(ao, "id"),
			Label:   gojaStr(ao, "label"),
			Primary: gojaBool(ao, "primary"),
		})
	}
	return out
}

func decodeStringSlice(vm *goja.Runtime, v goja.Value) []string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	arr := v.ToObject(vm)
	if arr == nil {
		return nil
	}
	n := int(gojaLen(arr))
	if n <= 0 {
		return nil
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		el := arr.Get(gojaIdx(i))
		if el == nil || goja.IsUndefined(el) || goja.IsNull(el) {
			continue
		}
		out = append(out, el.String())
	}
	return out
}

func gojaStr(o *goja.Object, key string) string {
	v := o.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}

func gojaBool(o *goja.Object, key string) bool {
	v := o.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return false
	}
	return v.ToBoolean()
}

func gojaLen(o *goja.Object) int64 {
	v := o.Get("length")
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return 0
	}
	return v.ToInteger()
}

var smallIdxStrings = [...]string{
	"0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
	"10", "11", "12", "13", "14", "15", "16", "17", "18", "19",
	"20", "21", "22", "23", "24", "25", "26", "27", "28", "29",
	"30", "31", "32", "33", "34", "35", "36", "37", "38", "39",
	"40", "41", "42", "43", "44", "45", "46", "47", "48", "49",
	"50", "51", "52", "53", "54", "55", "56", "57", "58", "59",
	"60", "61", "62", "63",
}

func gojaIdx(i int) string {
	if i >= 0 && i < len(smallIdxStrings) {
		return smallIdxStrings[i]
	}
	return fmt.Sprintf("%d", i)
}
