package client_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	client "github.com/syself/hrobot-go"
)

// methodsWithoutCall lists the methods of RobotClient that don't call the webservice.
var methodsWithoutCall = map[string]bool{
	"SetBaseURL":     true,
	"SetUserAgent":   true,
	"GetVersion":     true,
	"SetCredentials": true,
}

var contextType = reflect.TypeOf((*context.Context)(nil)).Elem()

// slowServer returns a server that answers only after its handler is released.
// The returned function releases all handlers and closes the server.
func slowServer(t *testing.T) (*httptest.Server, func()) {
	t.Helper()
	release := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	var once sync.Once
	stop := func() {
		once.Do(func() {
			close(release)
			ts.Close()
		})
	}
	t.Cleanup(stop)
	return ts, stop
}

// callArgs returns the arguments for a method of RobotClient, with ctx as the first one.
func callArgs(t *testing.T, m reflect.Method, ctx context.Context) []reflect.Value {
	t.Helper()
	args := []reflect.Value{reflect.ValueOf(ctx)}
	for i := 1; i < m.Type.NumIn(); i++ {
		in := m.Type.In(i)
		switch in.Kind() {
		case reflect.Int:
			args = append(args, reflect.ValueOf(1))
		case reflect.String:
			args = append(args, reflect.ValueOf("123.123.123.123"))
		case reflect.Ptr:
			args = append(args, reflect.New(in.Elem()))
		default:
			t.Fatalf("%s: no test value for an argument of type %s", m.Name, in)
		}
	}
	return args
}

func TestEveryCallStopsWithContext(t *testing.T) {
	ts, _ := slowServer(t)
	robotClient := client.NewClient("user", "pass", client.WithBaseURL(ts.URL))

	iface := reflect.TypeOf((*client.RobotClient)(nil)).Elem()
	value := reflect.ValueOf(robotClient)
	for i := 0; i < iface.NumMethod(); i++ {
		m := iface.Method(i)
		if methodsWithoutCall[m.Name] {
			continue
		}
		t.Run(m.Name, func(t *testing.T) {
			if m.Type.NumIn() == 0 || m.Type.In(0) != contextType {
				t.Fatalf("%s calls the webservice but takes no context.Context as first argument", m.Name)
			}
			ctx, cancel := context.WithCancel(context.Background())
			timer := time.AfterFunc(50*time.Millisecond, cancel)
			defer timer.Stop()

			start := time.Now()
			out := value.MethodByName(m.Name).Call(callArgs(t, m, ctx))
			elapsed := time.Since(start)

			err, _ := out[len(out)-1].Interface().(error)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s returned %v, want an error that wraps context.Canceled", m.Name, err)
			}
			if elapsed > 5*time.Second {
				t.Fatalf("%s returned %s after the context ended", m.Name, elapsed)
			}
		})
	}
}

func TestCancelledContextSendsNoRequest(t *testing.T) {
	var requests int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
	}))
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	robotClient := client.NewClient("user", "pass", client.WithBaseURL(ts.URL))
	if _, err := robotClient.ServerGetList(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want an error that wraps context.Canceled", err)
	}
	if n := atomic.LoadInt32(&requests); n != 0 {
		t.Fatalf("the server got %d requests, want 0", n)
	}
}

func TestTimeoutOption(t *testing.T) {
	ts, _ := slowServer(t)
	robotClient := client.NewClient("user", "pass", client.WithBaseURL(ts.URL), client.WithTimeout(50*time.Millisecond))

	start := time.Now()
	_, err := robotClient.ServerGetList(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want an error that wraps context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("the call returned after %s, want about 50ms", elapsed)
	}
}

func TestTwoClientsWithDifferentSettings(t *testing.T) {
	type seen struct {
		mu     sync.Mutex
		logins map[string]int
	}
	newServer := func(s *seen) *httptest.Server {
		s.logins = map[string]int{}
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _, _ := r.BasicAuth()
			s.mu.Lock()
			s.logins[user+" "+r.Header.Get("User-Agent")]++
			s.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("[]"))
		}))
	}
	var seenA, seenB seen
	tsA := newServer(&seenA)
	defer tsA.Close()
	tsB := newServer(&seenB)
	defer tsB.Close()

	var transportCalls int32
	httpClientB := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&transportCalls, 1)
		return http.DefaultTransport.RoundTrip(r)
	})}

	clientA := client.NewClient("user-a", "pass-a", client.WithBaseURL(tsA.URL), client.WithUserAgent("agent-a"))
	clientB := client.NewClient("user-b", "pass-b", client.WithBaseURL(tsB.URL+"/"), client.WithUserAgent("agent-b"),
		client.WithHTTPClient(httpClientB))

	const calls = 10
	var wg sync.WaitGroup
	errs := make(chan error, 2*calls)
	for i := 0; i < calls; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := clientA.ServerGetList(context.Background())
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := clientB.ServerGetList(context.Background())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	if want := map[string]int{"user-a agent-a": calls}; !reflect.DeepEqual(seenA.logins, want) {
		t.Errorf("server A saw %v, want %v", seenA.logins, want)
	}
	if want := map[string]int{"user-b agent-b": calls}; !reflect.DeepEqual(seenB.logins, want) {
		t.Errorf("server B saw %v, want %v", seenB.logins, want)
	}
	if n := atomic.LoadInt32(&transportCalls); n != calls {
		t.Errorf("the HTTP client of B sent %d requests, want %d", n, calls)
	}
}

func TestNilContext(t *testing.T) {
	robotClient := client.NewClient("user", "pass", client.WithBaseURL("http://127.0.0.1:1"))
	//nolint:staticcheck // The test checks that a nil context gives an error and no panic.
	if _, err := robotClient.ServerGetList(nil); err == nil {
		t.Fatal("expected an error for a nil context")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
