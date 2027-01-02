//go:build darwin || windows || linux

package notify

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type fakeRuntime struct {
	mu            sync.Mutex
	calls         []string
	available     bool
	initializeErr error
	sendErr       error
	checkResult   bool
	checkErr      error
	requestResult bool
	requestErr    error
	sent          []wailsruntime.NotificationOptions
	cleaned       int
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{available: true, requestResult: true}
}

func (f *fakeRuntime) record(call string) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
}

func (f *fakeRuntime) api() runtimeAPI {
	return runtimeAPI{
		initialize: func(context.Context) error {
			f.record("initialize")
			return f.initializeErr
		},
		cleanup: func(context.Context) {
			f.record("cleanup")
			f.mu.Lock()
			f.cleaned++
			f.mu.Unlock()
		},
		available: func(context.Context) bool { return f.available },
		checkAuthorization: func(context.Context) (bool, error) {
			f.record("check")
			return f.checkResult, f.checkErr
		},
		requestAuthorization: func(context.Context) (bool, error) {
			f.record("request")
			return f.requestResult, f.requestErr
		},
		send: func(_ context.Context, options wailsruntime.NotificationOptions) error {
			f.record("send")
			f.mu.Lock()
			f.sent = append(f.sent, options)
			f.mu.Unlock()
			return f.sendErr
		},
	}
}

func (f *fakeRuntime) callCount(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, value := range f.calls {
		if value == call {
			count++
		}
	}
	return count
}

func TestWailsNotifierInitializesOnceAndReportsUnavailable(t *testing.T) {
	ctx := context.Background()

	unavailable := newFakeRuntime()
	unavailable.available = false
	notifier := newNotifier(unavailable.api())
	if err := notifier.Initialize(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Initialize() on unavailable host = %v, want ErrUnavailable", err)
	}
	if unavailable.callCount("initialize") != 0 {
		t.Fatal("unavailable host still initialized the notification runtime")
	}
	if err := notifier.Notify(ctx, Notification{ID: "mail:1", Title: "New mail"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Notify() before initialization = %v, want ErrUnavailable", err)
	}
	if _, err := notifier.RequestPermission(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("RequestPermission() before initialization = %v, want ErrUnavailable", err)
	}

	failing := newFakeRuntime()
	failing.initializeErr = errors.New("dbus missing")
	notifier = newNotifier(failing.api())
	if err := notifier.Initialize(ctx); err == nil || !errors.Is(err, failing.initializeErr) {
		t.Fatalf("Initialize() error = %v, want wrapped host error", err)
	}
	if err := notifier.Notify(ctx, Notification{ID: "mail:1", Title: "New mail"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Notify() after failed initialization = %v, want ErrUnavailable", err)
	}

	healthy := newFakeRuntime()
	notifier = newNotifier(healthy.api())
	if err := notifier.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if err := notifier.Initialize(ctx); err != nil {
		t.Fatalf("second Initialize() error = %v", err)
	}
	if healthy.callCount("initialize") != 1 {
		t.Fatalf("initialize calls = %d, want 1", healthy.callCount("initialize"))
	}
	notifier.Close(ctx)
	notifier.Close(ctx)
	if healthy.callCount("cleanup") != 1 {
		t.Fatalf("cleanup calls = %d, want 1", healthy.callCount("cleanup"))
	}
	if err := notifier.Notify(ctx, Notification{ID: "mail:1", Title: "New mail"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Notify() after Close = %v, want ErrClosed", err)
	}
	if err := notifier.Initialize(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("Initialize() after Close = %v, want ErrClosed", err)
	}
}

func TestWailsNotifierSendsNormalizedNotification(t *testing.T) {
	ctx := context.Background()
	runtime := newFakeRuntime()
	notifier := newNotifier(runtime.api())
	if err := notifier.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	data := map[string]any{"threadId": "thr_1", "messageId": "msg_1"}
	err := notifier.Notify(ctx, Notification{
		ID:       " mail:msg_1 ",
		Title:    " New mail from Maya ",
		Subtitle: " Studio inbox ",
		Body:     " Subject\nPreview ",
		Data:     data,
	})
	if err != nil {
		t.Fatalf("Notify() error = %v", err)
	}
	if len(runtime.sent) != 1 {
		t.Fatalf("sent notifications = %d, want 1", len(runtime.sent))
	}
	want := wailsruntime.NotificationOptions{
		ID: "mail:msg_1", Title: "New mail from Maya", Subtitle: "Studio inbox",
		Body: "Subject\nPreview", Data: data,
	}
	if !reflect.DeepEqual(runtime.sent[0], want) {
		t.Fatalf("sent options = %+v, want %+v", runtime.sent[0], want)
	}

	runtime.sendErr = errors.New("notification daemon unavailable")
	if err := notifier.Notify(ctx, Notification{ID: "mail:msg_2", Title: "New mail"}); !errors.Is(err, runtime.sendErr) {
		t.Fatalf("Notify() host error = %v, want wrapped send error", err)
	}
}

func TestWailsNotifierRejectsInvalidNotificationWithoutHostCall(t *testing.T) {
	ctx := context.Background()
	runtime := newFakeRuntime()
	notifier := newNotifier(runtime.api())
	if err := notifier.Initialize(ctx); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	for _, invalid := range []Notification{
		{ID: "", Title: "New mail"},
		{ID: "mail:msg_1", Title: "  "},
	} {
		if err := notifier.Notify(ctx, invalid); !errors.Is(err, errInvalidNotification) {
			t.Fatalf("Notify(%+v) error = %v, want errInvalidNotification", invalid, err)
		}
	}
	if len(runtime.sent) != 0 || runtime.callCount("send") != 0 {
		t.Fatal("invalid notification reached the host notification centre")
	}
}
