package demo

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// sample is the stand-in for the API of one app. Its data must be the same on every load: random numbers
// come from newRandom(key), times count back from Request.Now.
//
// Get and Write return what is sent as JSON, an Answer for another status, or nil for "not found". Lists
// are never nil, they would become null.
type sample interface {
	// Manifest is the answer of /core/manifest. The keys of its menu are those of the module's pages.
	Manifest() M
	Get(r *Request) any
	// Write answers POST, PUT, PATCH and DELETE. What succeeds is remembered, see app.remember.
	Write(r *Request) any
}

// actor is a sample with actions: writes to one path that change fields of another, like
// POST /api/monitors/web/pause.
type actor interface {
	// Action returns the path of the changed object and its fields, "" when the request is no action.
	Action(r *Request) (path string, fields M)
}

// Request is a request of Core to an app.
type Request struct {
	Method string
	Path   string // decoded
	Query  url.Values
	Body   M
	Now    time.Time // UTC

	app *app
}

// Answer is an answer with a status other than 200.
type Answer struct {
	Status int
	Body   any // nil = none
}

// File is a body that is no JSON, e.g. a download.
type File struct {
	Type    string
	Content []byte
}

func created(body M) Answer { return Answer{Status: http.StatusCreated, Body: body} }

var noContent = Answer{Status: http.StatusNoContent}

// ago is the time that many seconds before now, as the apps write it.
func (r *Request) ago(seconds int) string {
	return r.Now.Add(-time.Duration(seconds) * time.Second).Format("2006-01-02T15:04:05Z")
}

// agoUnix is ago in seconds since 1970.
func (r *Request) agoUnix(seconds int) int64 { return r.Now.Unix() - int64(seconds) }

// remembered are the fields written to path so far, for answers that depend on another path.
func (r *Request) remembered(path string) M { return object(r.app.put[path]) }

// ---- remembered changes ------------------------------------------------------------------------

// app is a sample with what has been written to it. The data of a sample is made anew for every request,
// so a write alone would change nothing that can be seen. It is kept here until Core ends and laid over
// the answers that follow:
//
//	PUT, PATCH <path>   its fields replace those of <path> and of the item <path> in a list
//	DELETE <path>       the item leaves the lists, GET <path> answers 404
//	POST <path> (201)   the returned object joins the list of GET <path>
//	an action           see actor
type app struct {
	sample
	mu      sync.Mutex
	put     M // path → fields
	deleted map[string]bool
	created map[string][]M
}

func (a *app) answer(r *Request) (int, any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	var found any
	switch {
	case r.Path == "/core/health":
		found = M{"ok": true}
	case r.Path == "/core/manifest":
		found = a.Manifest()
	case r.Path == "/core/backup/prepare":
		found = noContent
	case read:
		found = a.Get(r)
	default:
		found = a.Write(r)
	}
	missing := M{"error": "Nicht gefunden (Demo)."}
	if found == nil {
		return http.StatusNotFound, missing
	}
	answer, special := found.(Answer)
	if !special {
		answer = Answer{Status: http.StatusOK, Body: found}
	}
	switch answer.Body.(type) {
	case nil, string, File:
	default:
		answer.Body = plain(answer.Body)
	}
	switch {
	case strings.HasPrefix(r.Path, "/core/"):
	case !read:
		answer.Body = a.remember(r, answer)
	case !special:
		if answer.Body = a.recall(r.Path, answer.Body); answer.Body == nil {
			return http.StatusNotFound, missing
		}
	}
	return answer.Status, answer.Body
}

// remember keeps a successful write. It returns the body to answer with: an item whose id was taken
// already gets the one it is remembered with.
func (a *app) remember(r *Request, answer Answer) any {
	if answer.Status >= 400 {
		return answer.Body
	}
	if act, ok := a.sample.(actor); ok {
		if target, fields := act.Action(r); target != "" {
			a.put[target] = merge(object(a.put[target]), object(fields))
			return answer.Body
		}
	}
	switch r.Method {
	case http.MethodDelete:
		a.deleted[r.Path] = true
		delete(a.put, r.Path)
	case http.MethodPut, http.MethodPatch:
		if len(r.Body) > 0 {
			a.put[r.Path] = merge(object(a.put[r.Path]), r.Body)
			delete(a.deleted, r.Path)
		}
	case http.MethodPost:
		item, ok := answer.Body.(M)
		if answer.Status != http.StatusCreated || !ok || itemID(item) == "" {
			break
		}
		key := "name"
		if _, ok := item["id"]; ok {
			key = "id"
		}
		for slices.ContainsFunc(a.created[r.Path], func(other M) bool { return itemID(other) == itemID(item) }) {
			if n, ok := item[key].(float64); ok {
				item[key] = n + 1
			} else {
				item[key] = itemID(item) + "-2"
			}
		}
		a.created[r.Path] = append(a.created[r.Path], item)
		return object(item)
	}
	return answer.Body
}

// recall lays the remembered changes over an answer, nil when it was deleted.
func (a *app) recall(at string, answer any) any {
	if a.deleted[at] {
		return nil
	}
	if list, ok := answer.(L); ok {
		return a.items(at, list, true)
	}
	answered, ok := answer.(M)
	if !ok {
		return answer
	}
	if fields, ok := a.put[at]; ok {
		answered = merge(answered, object(fields))
	}
	keys := slices.Sorted(maps.Keys(answered))

	// {"web": {"id": "web", …}, …}: items by their id
	if len(keys) > 0 && !slices.ContainsFunc(keys, func(k string) bool { return itemID(answered[k]) != k }) {
		list := make(L, 0, len(keys))
		for _, k := range keys {
			list = append(list, answered[k])
		}
		out := M{}
		for _, item := range a.items(at, list, true) {
			out[itemID(item)] = item
		}
		return out
	}
	// {"items": […], "total": 3}: new ones join the list that has the name of the path, else the first
	home := ""
	for _, k := range append([]string{path.Base(at), "items"}, keys...) {
		if isItems(answered[k]) {
			home = k
			break
		}
	}
	for _, k := range keys {
		if isItems(answered[k]) {
			answered[k] = a.items(at, answered[k].(L), k == home)
		}
	}
	return answered
}

func isItems(v any) bool {
	list, ok := v.(L)
	return ok && len(list) > 0 && itemID(list[0]) != ""
}

// items lays the changes of single items over a list.
func (a *app) items(at string, list L, withNew bool) L {
	// some lists are read below another item and written flat: GET /api/zones/5/records, PUT /api/records/12
	bases := slices.Compact([]string{at, "/api/" + path.Base(at)})
	out, ids := L{}, map[string]bool{}
	for _, v := range list {
		id := itemID(v)
		if id == "" {
			out = append(out, v)
			continue
		}
		gone := false
		for _, base := range bases {
			gone = gone || a.deleted[base+"/"+id]
			if fields, ok := a.put[base+"/"+id]; ok {
				v = merge(v.(M), object(fields))
			}
		}
		if !gone {
			out, ids[id] = append(out, v), true
		}
	}
	if withNew {
		for _, item := range a.created[at] {
			if id := itemID(item); !ids[id] && !a.deleted[at+"/"+id] {
				out = append(out, merge(object(item), object(a.put[at+"/"+id])))
			}
		}
	}
	return out
}

// itemID is the id of an item, else its name (shares, groups), "" without one.
func itemID(v any) string {
	item, _ := v.(M)
	for _, key := range []string{"id", "name"} {
		switch id := item[key].(type) {
		case string:
			if id != "" {
				return id
			}
		case float64:
			return strconv.FormatFloat(id, 'f', -1, 64)
		}
	}
	return ""
}

// merge puts changes into base: objects key by key, lists and values as a whole.
func merge(base, changes M) M {
	for key, v := range changes {
		was, isObject := base[key].(M)
		if now, ok := v.(M); ok && isObject {
			v = merge(was, now)
		}
		base[key] = v
	}
	return base
}

// object is v as an object of its own, empty when it is none.
func object(v any) M {
	if m, ok := plain(v).(M); ok {
		return m
	}
	return M{}
}

// plain is v as JSON reads it: a copy of nothing but objects, lists, texts, numbers and booleans.
func plain(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // the sample data is at fault
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}
