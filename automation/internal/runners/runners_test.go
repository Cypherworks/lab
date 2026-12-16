package runners

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const token = "forgejo-token-example"

// maxLimit caps every list page, as a server's MAX_RESPONSE_ITEMS would.
const maxLimit = 30

// fakeForgejo holds an org's runners and answers Forgejo's runner API.
type fakeForgejo struct {
	t       *testing.T
	mu      sync.Mutex
	srvURL  string
	runners map[int64]map[string]any
	nextID  int64
	status  int
	created map[string]any
	pages   []int
	uuid    string
	secret  string
	base    string
}

func newFake(t *testing.T) (*fakeForgejo, *Client) {
	t.Helper()
	return newFakeFor(t, "example", "/api/v1/orgs/example/actions/runners")
}

// newFakeFor answers the runner API at base for a client of org.
func newFakeFor(t *testing.T, org, base string) (*fakeForgejo, *Client) {
	t.Helper()
	f := &fakeForgejo{t: t, runners: map[int64]map[string]any{}, nextID: 4193,
		uuid: "6a1f5c2e-9d3b-4c8e-a1f0-2b7d9e4c6a10", secret: "runner-secret-example", base: base}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.srvURL = srv.URL
	return f, &Client{BaseURL: srv.URL, HTTP: srv.Client(), Token: token, Org: org}
}

func (f *fakeForgejo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "token "+token {
		http.Error(w, "bad credentials", http.StatusUnauthorized)
		return
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		fmt.Fprint(w, `{"message":"runner-secret-looking body"}`)
		return
	}
	base := f.base
	if !strings.HasPrefix(r.URL.Path, base) {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, base)
	switch {
	case r.Method == http.MethodPost && path == "":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.created = body
		id := f.nextID
		f.nextID++
		f.runners[id] = map[string]any{
			"id": id, "uuid": f.uuid, "name": body["name"], "status": "offline",
			"ephemeral": body["ephemeral"], "labels": []string{},
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "uuid": f.uuid, "token": f.secret})
	case r.Method == http.MethodGet && path == "":
		f.list(w, r)
	case strings.HasPrefix(path, "/"):
		id, err := strconv.ParseInt(strings.TrimPrefix(path, "/"), 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		runner, ok := f.runners[id]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "runner not found"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, runner)
		case http.MethodDelete:
			delete(f.runners, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method", http.StatusMethodNotAllowed)
		}
	default:
		http.NotFound(w, r)
	}
}

// list serves runners in id order as a bare array, at most maxLimit a page.
func (f *fakeForgejo) list(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if limit < 1 || page < 1 {
		http.Error(w, "want limit and page", http.StatusBadRequest)
		return
	}
	limit = min(limit, maxLimit)
	f.pages = append(f.pages, page)
	ids := []int64{}
	for id := range f.runners {
		ids = append(ids, id)
	}
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	out := []map[string]any{}
	for i := (page - 1) * limit; i < len(ids) && i < page*limit; i++ {
		out = append(out, f.runners[ids[i]])
	}
	writeJSON(w, http.StatusOK, out)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestRegisterCreatesAnEphemeralRunnerAndReturnsItsRunnerFile(t *testing.T) {
	f, c := newFake(t)
	r, file, err := c.Register(context.Background(), "docker-runner-1-20261212T150006Z",
		[]string{"docker:host"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "docker-runner-1-20261212T150006Z", "ephemeral": true}
	if !reflect.DeepEqual(f.created, want) {
		t.Fatalf("request body = %v, want %v", f.created, want)
	}
	if r != (Runner{ID: 4193, Name: "docker-runner-1-20261212T150006Z", Status: "offline"}) {
		t.Fatalf("runner = %+v", r)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(file), &got); err != nil {
		t.Fatalf("runner file isn't JSON: %v", err)
	}
	wantFile := map[string]any{
		"id": float64(4193), "uuid": f.uuid, "name": "docker-runner-1-20261212T150006Z",
		"token": f.secret, "address": f.srvURL, "labels": []any{"docker:host"},
	}
	if !reflect.DeepEqual(got, wantFile) {
		t.Fatalf("runner file = %v, want %v", got, wantFile)
	}
}

func TestWithNoOrgRunnersAreTheInstances(t *testing.T) {
	f, c := newFakeFor(t, "", "/api/v1/admin/actions/runners")
	r, _, err := c.Register(context.Background(), "docker-runner-1-20261216T120000Z", []string{"docker:host"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, err := c.Get(context.Background(), r.ID); err != nil {
		t.Fatalf("Get: %v", err)
	}
	all, err := c.List(context.Background())
	if err != nil || len(all) != 1 {
		t.Fatalf("List = %v, %v; want the one instance runner", all, err)
	}
	if err := c.Delete(context.Background(), r.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(f.runners) != 0 {
		t.Fatalf("runners left: %v", f.runners)
	}
}

func TestRegisterFailureNamesTheStatusButNotTheBody(t *testing.T) {
	f, c := newFake(t)
	f.status = http.StatusForbidden
	_, file, err := c.Register(context.Background(), "docker-runner-1-x", []string{"docker:host"})
	if err == nil {
		t.Fatal("register succeeded on a 403")
	}
	if file != "" {
		t.Fatalf("runner file = %q on failure", file)
	}
	if !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "secret-looking") {
		t.Fatalf("error = %q, want the status and no response body", err)
	}
}

func TestRegisterWithoutACredentialIsAnError(t *testing.T) {
	for _, tc := range []struct{ name, uuid, secret string }{
		{"no uuid", "", "runner-secret-example"},
		{"no token", "runner-uuid-example", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, c := newFake(t)
			f.uuid, f.secret = tc.uuid, tc.secret
			if _, _, err := c.Register(context.Background(), "x", []string{"docker:host"}); err == nil {
				t.Fatal("register succeeded without a uuid and token")
			}
		})
	}
}

func TestNoErrorCarriesTheToken(t *testing.T) {
	_, c := newFake(t)
	c.Token = "forgejo-token-wrong"
	_, _, err := c.Register(context.Background(), "x", []string{"docker:host"})
	if err == nil || strings.Contains(err.Error(), "forgejo-token") {
		t.Fatalf("error = %v, want a refusal without the token", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("error = %q, want the 401", err)
	}
}

func TestGetReportsTheStatus(t *testing.T) {
	f, c := newFake(t)
	f.runners[7] = map[string]any{"id": 7, "name": "docker-runner-2-x", "status": "active"}
	r, err := c.Get(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if r != (Runner{ID: 7, Name: "docker-runner-2-x", Status: "active"}) {
		t.Fatalf("runner = %+v", r)
	}
}

func TestRunnerIsBusyOnlyWhileActive(t *testing.T) {
	for status, busy := range map[string]bool{"active": true, "idle": false, "offline": false} {
		if got := (Runner{Status: status}).Busy(); got != busy {
			t.Errorf("Busy() for %q = %v, want %v", status, got, busy)
		}
	}
}

func TestRunnerIsOnlineUnlessOffline(t *testing.T) {
	for status, online := range map[string]bool{"active": true, "idle": true, "offline": false} {
		if got := (Runner{Status: status}).Online(); got != online {
			t.Errorf("Online() for %q = %v, want %v", status, got, online)
		}
	}
}

func TestGetOfAGoneRunnerIsErrNotFound(t *testing.T) {
	_, c := newFake(t)
	_, err := c.Get(context.Background(), 99)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestGetOtherFailuresAreNotErrNotFound(t *testing.T) {
	f, c := newFake(t)
	f.status = http.StatusBadGateway
	_, err := c.Get(context.Background(), 7)
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want a non-NotFound error", err)
	}
}

func TestDeleteRemovesTheRunnerAndToleratesOneAlreadyGone(t *testing.T) {
	f, c := newFake(t)
	f.runners[7] = map[string]any{"id": 7, "name": "docker-runner-1-x", "status": "offline"}
	if err := c.Delete(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.runners[7]; ok {
		t.Fatal("runner still registered")
	}
	if err := c.Delete(context.Background(), 7); err != nil {
		t.Fatalf("second delete: %v, want nil for a runner already gone", err)
	}
}

func TestDeleteFailureIsAnError(t *testing.T) {
	f, c := newFake(t)
	f.status = http.StatusInternalServerError
	if err := c.Delete(context.Background(), 7); err == nil {
		t.Fatal("delete succeeded on a 500")
	}
}

func TestListReadsEveryPageEvenWhenTheServerCapsThePageSize(t *testing.T) {
	f, c := newFake(t)
	for id := int64(1); id <= 75; id++ {
		f.runners[id] = map[string]any{"id": id, "name": fmt.Sprintf("r-%d", id), "status": "offline"}
	}
	got, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 75 || got[0].ID != 1 || got[74].ID != 75 {
		t.Fatalf("got %d runners, want ids 1 to 75", len(got))
	}
	if !reflect.DeepEqual(f.pages, []int{1, 2, 3, 4}) {
		t.Fatalf("pages fetched = %v, want [1 2 3 4]", f.pages)
	}
}

func TestListFailureIsAnError(t *testing.T) {
	f, c := newFake(t)
	f.status = http.StatusServiceUnavailable
	if _, err := c.List(context.Background()); err == nil {
		t.Fatal("list succeeded on a 503")
	}
}
