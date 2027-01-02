package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/backend/memory"
)

func TestWebhookNotificationIsSignedQueuedAndStoredEncrypted(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	now := formatTime(app.clock())
	if _, err := app.store.DB().ExecContext(t.Context(), `INSERT INTO accounts(
		id, owner_user_id, provider, name, email, status, accent, capabilities, created_at, updated_at
	) VALUES ('acct_notify', 'local-user', 'local', 'Studio Inbox', 'studio@example.test', 'connected', '#2563d9', '[]', ?, ?)`,
		now, now); err != nil {
		t.Fatalf("insert notification account: %v", err)
	}

	received := make(chan *http.Request, 1)
	body := make(chan []byte, 1)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		received <- r
		body <- raw
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	channel, err := app.CreateNotificationChannel(t.Context(), principal, NotificationChannelInput{
		Name: "Studio webhook", Type: notificationTypeWebhook,
		URL: receiver.URL + "/hooks/token-secret", Secret: "signing-secret",
	})
	requireNoError(t, err)
	safeJSON, _ := json.Marshal(channel)
	for _, secret := range []string{"signing-secret", "token-secret"} {
		if bytes.Contains(safeJSON, []byte(secret)) {
			t.Fatalf("safe notification response contains %q: %s", secret, safeJSON)
		}
	}
	if channel.TargetSummary == "" || !channel.SecretConfigured || channel.URL != "" {
		t.Fatalf("unexpected safe channel response: %+v", channel)
	}

	app.enqueueMailNotification(t.Context(), app.completeMailReceivedPayload(t.Context(), "acct_notify", "thr_new", "msg_new", MailReceivedPayload{
		From: "sender@example.test", FromName: "Maya", Subject: "Project update", Preview: "The new draft is ready.",
	}))
	var sealed []byte
	if err := app.store.DB().QueryRowContext(t.Context(),
		"SELECT payload_cipher FROM notification_deliveries WHERE channel_id = ?", channel.ID).Scan(&sealed); err != nil {
		t.Fatalf("read queued notification: %v", err)
	}
	if bytes.Contains(sealed, []byte("Project update")) {
		t.Fatal("queued notification payload was stored in plaintext")
	}
	app.processNotificationDeliveries(t.Context())

	request := <-received
	raw := <-body
	signature := hmac.New(sha256.New, []byte("signing-secret"))
	_, _ = signature.Write(raw)
	expected := "sha256=" + hex.EncodeToString(signature.Sum(nil))
	if request.Header.Get("X-OpenMailX-Event") != "mail.received" ||
		request.Header.Get("X-OpenMailX-Signature") != expected ||
		!bytes.Contains(raw, []byte(`"subject":"Project update"`)) {
		t.Fatalf("unexpected webhook request: headers=%v body=%s", request.Header, raw)
	}
	deliveries, err := app.ListNotificationDeliveries(t.Context(), principal, 10)
	requireNoError(t, err)
	if len(deliveries) != 1 || deliveries[0].Status != "sent" || deliveries[0].Attempts != 1 {
		t.Fatalf("unexpected deliveries: %+v", deliveries)
	}
}

func TestCommonPushChannelFormats(t *testing.T) {
	tests := []struct {
		name      string
		channel   func(string) NotificationChannelInput
		contains  string
		header    string
		mediaType string
	}{
		{
			name: "ntfy",
			channel: func(serverURL string) NotificationChannelInput {
				return NotificationChannelInput{Name: "ntfy", Type: notificationTypeNtfy, ServerURL: serverURL + "/tenant-secret", Target: "inbox", Token: "ntfy-token"}
			},
			contains:  "Test notification",
			header:    "Bearer ntfy-token",
			mediaType: "text/plain; charset=utf-8",
		},
		{
			name: "bark",
			channel: func(serverURL string) NotificationChannelInput {
				return NotificationChannelInput{Name: "Bark", Type: notificationTypeBark, ServerURL: serverURL, Target: "device-key", Group: "Mail"}
			},
			contains: `"device_key":"device-key"`,
		},
		{
			name: "discord",
			channel: func(serverURL string) NotificationChannelInput {
				return NotificationChannelInput{Name: "Discord", Type: notificationTypeDiscord, URL: serverURL + "/discord"}
			},
			contains: `"content"`,
		},
		{
			name: "slack",
			channel: func(serverURL string) NotificationChannelInput {
				return NotificationChannelInput{Name: "Slack", Type: notificationTypeSlack, URL: serverURL + "/slack"}
			},
			contains: `"text"`,
		},
		{
			name: "feishu",
			channel: func(serverURL string) NotificationChannelInput {
				return NotificationChannelInput{Name: "Feishu", Type: notificationTypeFeishu, URL: serverURL + "/feishu", Secret: "feishu-secret"}
			},
			contains: `"sign"`,
		},
		{
			name: "dingtalk",
			channel: func(serverURL string) NotificationChannelInput {
				return NotificationChannelInput{Name: "DingTalk", Type: notificationTypeDingTalk, URL: serverURL + "/dingtalk", Secret: "ding-secret"}
			},
			contains: `"msgtype":"text"`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := newTestService(t, false)
			var raw []byte
			var authorization string
			var mediaType string
			var requestURI string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ = io.ReadAll(r.Body)
				authorization = r.Header.Get("Authorization")
				mediaType = r.Header.Get("Content-Type")
				requestURI = r.URL.RequestURI()
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			channel, err := app.CreateNotificationChannel(t.Context(), app.UserPrincipal(), test.channel(server.URL))
			requireNoError(t, err)
			safeJSON, _ := json.Marshal(channel)
			if test.name == "ntfy" && (channel.ServerURL != "" || strings.Contains(string(safeJSON), "tenant-secret")) {
				t.Fatalf("safe ntfy response exposed its server URL: %s", safeJSON)
			}
			err = app.TestNotificationChannel(t.Context(), app.UserPrincipal(), channel.ID)
			requireNoError(t, err)
			if !strings.Contains(string(raw), test.contains) {
				t.Fatalf("body = %s, want %q", raw, test.contains)
			}
			if test.header != "" && authorization != test.header {
				t.Fatalf("Authorization = %q, want %q", authorization, test.header)
			}
			if test.mediaType != "" && mediaType != test.mediaType {
				t.Fatalf("Content-Type = %q, want %q", mediaType, test.mediaType)
			}
			if test.name == "dingtalk" && (!strings.Contains(requestURI, "timestamp=") || !strings.Contains(requestURI, "sign=")) {
				t.Fatalf("DingTalk request did not include a signature query: %s", requestURI)
			}
		})
	}
}

func TestTelegramChannelValidatesCredentialsWithoutExposingThem(t *testing.T) {
	app := newTestService(t, false)
	channel, err := app.CreateNotificationChannel(t.Context(), app.UserPrincipal(), NotificationChannelInput{
		Name: "Telegram inbox", Type: notificationTypeTelegram, Token: "12345:bot-token", Target: "-100123456",
	})
	requireNoError(t, err)
	if !channel.TokenConfigured || channel.Target != "" || channel.TargetSummary != "configured destination" {
		t.Fatalf("unexpected Telegram channel response: %+v", channel)
	}
	_, err = app.CreateNotificationChannel(t.Context(), app.UserPrincipal(), NotificationChannelInput{
		Name: "Invalid Telegram", Type: notificationTypeTelegram, Token: "not-a-token", Target: "123",
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
}

func TestNotificationChannelUpdatePreservesSecretsAndTogglesDelivery(t *testing.T) {
	app := newTestService(t, false)
	principal := app.UserPrincipal()
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()

	channel, err := app.CreateNotificationChannel(t.Context(), principal, NotificationChannelInput{
		Name: "Webhook", Type: notificationTypeWebhook, URL: receiver.URL + "/secret-path", Secret: "signing-secret",
	})
	requireNoError(t, err)

	disabled := false
	channel, err = app.UpdateNotificationChannel(t.Context(), principal, channel.ID, NotificationChannelInput{Enabled: &disabled})
	requireNoError(t, err)
	if channel.Enabled || !channel.SecretConfigured {
		t.Fatalf("unexpected channel after toggle: %+v", channel)
	}

	channel, err = app.UpdateNotificationChannel(t.Context(), principal, channel.ID, NotificationChannelInput{Name: "Renamed webhook"})
	requireNoError(t, err)
	config, err := app.openNotificationConfig(t.Context(), ownerID(principal), channel.ID)
	requireNoError(t, err)
	if channel.Name != "Renamed webhook" || config.URL != receiver.URL+"/secret-path" || config.Secret != "signing-secret" {
		t.Fatalf("editing removed configured webhook values: channel=%+v config=%+v", channel, config)
	}
}

// TestNewUnreadMailPublishesMailReceivedEventWithoutExternalChannels proves
// that local alert surfaces (the desktop notification centre) receive the
// shared mail.received contract even when the owner never configured an
// external notification channel.
func TestNewUnreadMailPublishesMailReceivedEventWithoutExternalChannels(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	app.syncAccountByID(t.Context(), account.ID, true)

	history, _, unsubscribeHistory := app.Events().Subscribe(ownerID(user), 0)
	var afterID uint64
	if len(history) > 0 {
		afterID = history[len(history)-1].ID
	}
	unsubscribeHistory()
	_, events, unsubscribe := app.Events().Subscribe(ownerID(user), afterID)
	defer unsubscribe()

	raw := strings.Join([]string{
		"From: Maya Lin <maya@example.test>",
		"To: Aster Studio <hello@example.test>",
		"Subject: Desktop alert",
		"Date: Sat, 19 Dec 2026 08:00:00 +0000",
		"Message-ID: <desktop-alert-7@example.test>",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Please review the launch checklist before noon.",
	}, "\r\n")
	lastUID := fixture.inbox.Messages[len(fixture.inbox.Messages)-1].Uid
	fixture.inbox.Messages = append(fixture.inbox.Messages, &memory.Message{
		Uid: lastUID + 1, Date: testEpoch, Flags: []string{}, Size: uint32(len(raw)), Body: []byte(raw),
	})
	app.syncAccountByID(t.Context(), account.ID, true)

	var received MailReceivedPayload
	timeout := time.After(2 * time.Second)
	for received.MessageID == "" {
		select {
		case event := <-events:
			if event.Type != "mail.received" {
				continue
			}
			payload, ok := event.Data.(MailReceivedPayload)
			if !ok {
				t.Fatalf("mail.received payload has type %T", event.Data)
			}
			received = payload
		case <-timeout:
			t.Fatal("new unread mail did not publish mail.received")
		}
	}
	if received.Event != "mail.received" || received.OccurredAt.IsZero() {
		t.Fatalf("mail.received metadata = %+v", received)
	}
	if received.AccountID != account.ID || received.Account == "" || received.Email == "" {
		t.Fatalf("mail.received account facts = %+v", received)
	}
	if received.ThreadID == "" || received.From != "maya@example.test" || received.FromName != "Maya Lin" {
		t.Fatalf("mail.received sender facts = %+v", received)
	}
	if received.Subject != "Desktop alert" || !strings.Contains(received.Preview, "launch checklist") {
		t.Fatalf("mail.received content = %+v", received)
	}
	if got, want := received.NotificationTitle(), "New mail from Maya Lin"; got != want {
		t.Fatalf("NotificationTitle() = %q, want %q", got, want)
	}
	if got := received.NotificationText(); !strings.HasPrefix(got, "Desktop alert\n") {
		t.Fatalf("NotificationText() = %q", got)
	}
	// No external channel exists, so nothing may be queued for delivery:
	// local alerts consume the event, they do not reuse the delivery table.
	deliveries, err := app.ListNotificationDeliveries(t.Context(), user, 10)
	requireNoError(t, err)
	if len(deliveries) != 0 {
		t.Fatalf("external deliveries were queued without channels: %+v", deliveries)
	}
}
