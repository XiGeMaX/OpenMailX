package service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	imapv1 "github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend"
	"github.com/emersion/go-imap/backend/memory"
	imapserver "github.com/emersion/go-imap/server"
	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"
	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/model"
)

const (
	testMailUsername = "mailbox-user"
	testMailPassword = "correct-app-password"

	testOAuthAccessToken          = "oauth-access-token-initial"
	testRefreshedOAuthAccessToken = "oauth-access-token-refreshed"
)

type protocolFixture struct {
	imapHost    string
	imapPort    int
	smtpHost    string
	smtpPort    int
	rootCAs     *x509.CertPool
	certificate tls.Certificate
	backend     *mailclient.Backend
	smtp        *captureSMTPBackend
	inbox       *memory.Mailbox
}

func newProtocolFixture(t *testing.T, implicitTLS bool) *protocolFixture {
	t.Helper()
	certificate, pool := testServerCertificate(t)
	memoryBackend := memory.New()
	rawUser, err := memoryBackend.Login(nil, "username", "password")
	if err != nil {
		t.Fatalf("prepare memory IMAP user: %v", err)
	}
	for _, folder := range []string{"Sent", "Drafts", "Archive", "Junk", "Trash"} {
		if err := rawUser.CreateMailbox(folder); err != nil {
			t.Fatalf("create %s mailbox: %v", folder, err)
		}
	}
	// The memory backend has fixed credentials. Re-wrap authentication with
	// the credentials used by this suite by translating at the transport edge.
	authBackend := &credentialBackend{Backend: memoryBackend, username: testMailUsername, password: testMailPassword}
	seedRaw, err := mailclient.BuildMessage(mailclient.OutgoingMessage{
		From:    mailclient.Address{Name: "Maya Lin", Address: "maya@example.test"},
		To:      []mailclient.Address{{Name: "Aster Studio", Address: "hello@example.test"}},
		Subject: "December planning", Body: "The plan is ready for review.",
		MessageID: "inbound-42@example.test", Date: testEpoch.Add(-time.Hour),
		Attachments: []mailclient.RawAttachment{{Filename: "plan.txt", MimeType: "text/plain", Content: []byte("local attachment")}},
	})
	if err != nil {
		t.Fatalf("build seed message: %v", err)
	}
	rawInbox, err := rawUser.GetMailbox("INBOX")
	if err != nil {
		t.Fatalf("get inbox: %v", err)
	}
	inbox, ok := rawInbox.(*memory.Mailbox)
	if !ok {
		t.Fatalf("memory inbox has unexpected type %T", rawInbox)
	}
	inbox.Messages = []*memory.Message{{
		Uid: 42, Date: testEpoch.Add(-time.Hour), Flags: []string{},
		Size: uint32(len(seedRaw)), Body: seedRaw,
	}}

	imapListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for IMAP: %v", err)
	}
	imapTLS := &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	if implicitTLS {
		imapListener = tls.NewListener(imapListener, imapTLS)
	}
	servedBackend := &moveBackend{Backend: authBackend}
	imapServer := imapserver.New(servedBackend)
	imapServer.TLSConfig = imapTLS
	imapServer.AllowInsecureAuth = false
	imapServer.Enable(imapIDExtension{})
	imapServer.EnableAuth("XOAUTH2", func(conn imapserver.Conn) sasl.Server {
		return newTestXOAuth2Server(func(username, accessToken string) error {
			if (username != testMailUsername && username != "hello@example.test") ||
				(accessToken != testOAuthAccessToken && accessToken != testRefreshedOAuthAccessToken) {
				return errors.New("invalid OAuth credentials")
			}
			user, err := servedBackend.Login(conn.Info(), testMailUsername, testMailPassword)
			if err != nil {
				return err
			}
			conn.Context().State = imapv1.AuthenticatedState
			conn.Context().User = user
			return nil
		})
	})
	go func() { _ = imapServer.Serve(imapListener) }()
	t.Cleanup(func() { _ = imapServer.Close() })

	smtpBackend := &captureSMTPBackend{username: testMailUsername, password: testMailPassword}
	smtpServer := gosmtp.NewServer(smtpBackend)
	smtpServer.Domain = "localhost"
	smtpServer.TLSConfig = imapTLS.Clone()
	smtpServer.AllowInsecureAuth = false
	smtpServer.MaxMessageBytes = 30 << 20
	smtpServer.ReadTimeout = 10 * time.Second
	smtpServer.WriteTimeout = 10 * time.Second
	smtpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for SMTP: %v", err)
	}
	if implicitTLS {
		smtpListener = tls.NewListener(smtpListener, imapTLS.Clone())
	}
	go func() { _ = smtpServer.Serve(smtpListener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = smtpServer.Shutdown(ctx)
	})

	imapTCP := imapListener.Addr().(*net.TCPAddr)
	smtpTCP := smtpListener.Addr().(*net.TCPAddr)
	return &protocolFixture{
		imapHost: "127.0.0.1", imapPort: imapTCP.Port,
		smtpHost: "127.0.0.1", smtpPort: smtpTCP.Port,
		rootCAs: pool, certificate: certificate,
		backend: &mailclient.Backend{TLSConfig: func(string) *tls.Config {
			return &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12}
		}},
		smtp:  smtpBackend,
		inbox: inbox,
	}
}

func newHTTPConnectProxy(t *testing.T, username, password string) (string, int) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for proxy: %v", err)
	}
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				request, readErr := http.ReadRequest(bufio.NewReader(client))
				if readErr != nil {
					return
				}
				expected := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
				if request.Method != http.MethodConnect || request.Header.Get("Proxy-Authorization") != expected {
					_, _ = io.WriteString(client, "HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n")
					return
				}
				target, dialErr := net.DialTimeout("tcp", request.Host, 3*time.Second)
				if dialErr != nil {
					_, _ = io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
					return
				}
				defer target.Close()
				if _, writeErr := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); writeErr != nil {
					return
				}
				done := make(chan struct{}, 1)
				go func() {
					_, _ = io.Copy(target, client)
					done <- struct{}{}
				}()
				_, _ = io.Copy(client, target)
				<-done
			}(connection)
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().(*net.TCPAddr)
	return address.IP.String(), address.Port
}

type imapIDExtension struct{}

func (imapIDExtension) Capabilities(imapserver.Conn) []string {
	return []string{"ID"}
}

func (imapIDExtension) Command(name string) imapserver.HandlerFactory {
	if name != "ID" {
		return nil
	}
	return func() imapserver.Handler {
		return imapIDHandler{}
	}
}

type imapIDHandler struct{}

func (imapIDHandler) Parse([]interface{}) error {
	return nil
}

func (imapIDHandler) Handle(imapserver.Conn) error {
	return nil
}

func (f *protocolFixture) input(password string, implicit bool) IMAPConnectionInput {
	security := mailclient.SecuritySTARTTLS
	if implicit {
		security = mailclient.SecurityTLS
	}
	return IMAPConnectionInput{
		Name: "Protocol Mail", Email: "hello@example.test", Accent: "#2563d9",
		IMAPHost: f.imapHost, IMAPPort: f.imapPort, IMAPSecurity: security, IMAPUsername: testMailUsername, IMAPPassword: password,
		SMTPHost: f.smtpHost, SMTPPort: f.smtpPort, SMTPSecurity: security, SMTPUsername: testMailUsername, SMTPPassword: password,
	}
}

func TestConnectionTestUsesAuthenticatedHTTPProxyWithoutSavingAccount(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	proxyHost, proxyPort := newHTTPConnectProxy(t, "proxy-user", "proxy-pass")
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	input := fixture.input(testMailPassword, false)
	input.ProxyType = "http"
	input.ProxyHost = proxyHost
	input.ProxyPort = proxyPort
	input.ProxyUsername = "proxy-user"
	input.ProxyPassword = "proxy-pass"

	result, err := app.TestIMAPConnection(t.Context(), app.UserPrincipal(), ConnectionTestInput{IMAPConnectionInput: input})
	requireNoError(t, err)
	if !result.OK || !result.IMAP || !result.SMTP || !result.Proxy {
		t.Fatalf("unexpected connection test result: %+v", result)
	}
	accounts, err := app.ListAccounts(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(accounts) != 0 {
		t.Fatal("connection test saved an account")
	}

	input.ProxyPassword = "wrong-proxy-password"
	_, err = app.TestIMAPConnection(t.Context(), app.UserPrincipal(), ConnectionTestInput{IMAPConnectionInput: input})
	requireErrorCode(t, err, "MAIL_CONNECTION_FAILED")
	accounts, err = app.ListAccounts(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(accounts) != 0 {
		t.Fatal("failed proxy test saved an account")
	}
}

func TestIMAPAccountSyncPolicyPersistsAndValidatesLimits(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend

	input := fixture.input(testMailPassword, false)
	input.SyncIntervalMinutes = 37
	input.SyncMessageLimit = 2400
	account, connection, err := app.CreateIMAPAccount(t.Context(), app.UserPrincipal(), input)
	requireNoError(t, err)
	if connection.SyncIntervalMinutes != 37 || connection.SyncMessageLimit != 2400 {
		t.Fatalf("created sync policy = %+v", connection)
	}

	input.SyncIntervalMinutes = 5
	input.SyncMessageLimit = 450
	_, connection, err = app.UpdateIMAPConnection(t.Context(), app.UserPrincipal(), account.ID, input)
	requireNoError(t, err)
	if connection.SyncIntervalMinutes != 5 || connection.SyncMessageLimit != 450 {
		t.Fatalf("updated sync policy = %+v", connection)
	}

	for _, invalid := range []func(*IMAPConnectionInput){
		func(value *IMAPConnectionInput) { value.SyncIntervalMinutes = 1441 },
		func(value *IMAPConnectionInput) { value.SyncIntervalMinutes = -1 },
		func(value *IMAPConnectionInput) { value.SyncMessageLimit = 9 },
		func(value *IMAPConnectionInput) { value.SyncMessageLimit = 5001 },
	} {
		candidate := fixture.input(testMailPassword, false)
		invalid(&candidate)
		_, _, createErr := app.CreateIMAPAccount(t.Context(), app.UserPrincipal(), candidate)
		requireErrorCode(t, createErr, "VALIDATION_ERROR")
	}
}

func TestFetchFolderBatchesStreamsBoundedBatches(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	fixture.inbox.Messages = make([]*memory.Message, 0, 85)
	for index := 0; index < 85; index++ {
		raw := []byte("From: sender@example.test\r\nSubject: Batch " + string(rune('A'+index%26)) + "\r\n\r\nBody")
		fixture.inbox.Messages = append(fixture.inbox.Messages, &memory.Message{
			Uid: uint32(100 + index), Date: testEpoch, Flags: []string{},
			Size: uint32(len(raw)), Body: raw,
		})
	}
	var (
		batches int
		total   int
	)
	snapshot, err := fixture.backend.FetchFolderBatches(
		t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"INBOX", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 85,
		func(_ mailclient.FolderSnapshot, messages []mailclient.RemoteMessage) error {
			batches++
			total += len(messages)
			if len(messages) > 40 {
				t.Fatalf("streamed batch has %d messages, want at most 40", len(messages))
			}
			return nil
		},
	)
	requireNoError(t, err)
	if batches != 3 || total != 85 || len(snapshot.Messages) != 0 ||
		snapshot.LastUID != uint32(184) {
		t.Fatalf("streamed snapshot = %+v, batches = %d, messages = %d", snapshot, batches, total)
	}
}

func TestIncrementalFetchUsesOldestPendingUIDsBeforeAdvancingCursor(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	fixture.inbox.Messages = make([]*memory.Message, 0, 5)
	for index := 0; index < 5; index++ {
		raw := []byte("From: sender@example.test\r\nSubject: Incremental\r\n\r\nBody")
		fixture.inbox.Messages = append(fixture.inbox.Messages, &memory.Message{
			Uid: uint32(101 + index), Date: testEpoch, Flags: []string{},
			Size: uint32(len(raw)), Body: raw,
		})
	}
	endpoint := mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS}
	credentials := mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword}
	probe, err := fixture.backend.FetchFolder(
		t.Context(), endpoint, credentials, "INBOX", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 1,
	)
	requireNoError(t, err)

	cursor := mailclient.FolderCursor{UIDValidity: probe.UIDValidity, LastUID: 100}
	for round, want := range [][]uint32{{101, 102}, {103, 104}, {105}} {
		snapshot, err := fixture.backend.FetchFolder(
			t.Context(), endpoint, credentials, "INBOX", cursor, testEpoch.Add(-48*time.Hour), 2,
		)
		requireNoError(t, err)
		if len(snapshot.Messages) != len(want) || snapshot.LastUID != want[len(want)-1] {
			t.Fatalf("round %d snapshot = UIDs %+v, last %d; want %v", round, snapshot.Messages, snapshot.LastUID, want)
		}
		for index, uid := range want {
			if snapshot.Messages[index].UID != uid {
				t.Fatalf("round %d message UID = %d, want %d", round, snapshot.Messages[index].UID, uid)
			}
		}
		cursor.LastUID = snapshot.LastUID
	}

	initial, err := fixture.backend.FetchFolder(
		t.Context(), endpoint, credentials, "INBOX", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 2,
	)
	requireNoError(t, err)
	if len(initial.Messages) != 2 || initial.Messages[0].UID != 104 || initial.Messages[1].UID != 105 {
		t.Fatalf("initial snapshot = %+v, want newest UIDs 104 and 105", initial.Messages)
	}
}

func TestIMAPAccountSyncSendAndWritebackLifecycle(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()

	before, err := app.ListAccounts(t.Context(), user)
	requireNoError(t, err)
	_, _, err = app.CreateIMAPAccount(t.Context(), user, fixture.input("wrong-password", false))
	requireErrorCode(t, err, "MAIL_CONNECTION_FAILED")
	afterFailure, err := app.ListAccounts(t.Context(), user)
	requireNoError(t, err)
	if len(afterFailure) != len(before) {
		t.Fatal("failed verification left a partially created account")
	}

	account, connection, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	if account.Provider != "imap" || !connection.Enabled {
		t.Fatalf("unexpected created connection: %+v %+v", account, connection)
	}
	safeJSON, err := json.Marshal(connection)
	requireNoError(t, err)
	if bytes.Contains(safeJSON, []byte(testMailPassword)) {
		t.Fatal("safe connection response contains the account password")
	}
	var sealed []byte
	if err := app.store.DB().QueryRowContext(t.Context(), "SELECT credential_cipher FROM account_connections WHERE account_id = ?", account.ID).Scan(&sealed); err != nil {
		t.Fatalf("read sealed credential: %v", err)
	}
	if bytes.Contains(sealed, []byte(testMailPassword)) {
		t.Fatal("sealed database credential contains plaintext")
	}

	restrictedSecret, err := app.CreateApiToken(t.Context(), user, CreateApiTokenInput{
		Name: "read only", Scopes: []string{"mail.read"}, AccountIDs: []string{account.ID},
	})
	requireNoError(t, err)
	restricted, err := app.AuthenticateApiToken(t.Context(), restrictedSecret.Value)
	requireNoError(t, err)
	_, err = app.GetIMAPConnection(t.Context(), restricted, account.ID)
	requireErrorCode(t, err, "FORBIDDEN")
	if _, _, err := app.CreateIMAPAccount(t.Context(), restricted, fixture.input(testMailPassword, false)); err == nil {
		t.Fatal("API token could create an account")
	}

	app.syncAccountByID(t.Context(), account.ID, true)
	if synced, syncErr := app.accountConnection(t.Context(), account.ID); syncErr != nil {
		t.Fatalf("read sync state: %v", syncErr)
	} else if synced.LastSyncError != "" {
		t.Fatalf("sync failed: %s", synced.LastSyncError)
	}
	threads, err := app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(threads.Items) != 1 {
		t.Fatalf("synced threads = %d, want 1", len(threads.Items))
	}
	detail, err := app.GetThread(t.Context(), user, threads.Items[0].ID)
	requireNoError(t, err)
	if len(detail.Messages) != 1 || detail.Messages[0].Body != "The plan is ready for review." {
		t.Fatalf("unexpected synced message: %+v", detail.Messages)
	}
	if len(detail.Messages[0].Attachments) != 1 {
		t.Fatalf("synced attachments = %+v", detail.Messages[0].Attachments)
	}
	attachment, err := app.DownloadAttachment(t.Context(), user, detail.Messages[0].Attachments[0].ID)
	requireNoError(t, err)
	if string(attachment.Content) != "local attachment" {
		t.Fatalf("downloaded attachment = %q", attachment.Content)
	}
	_, err = app.DownloadAttachment(t.Context(), restricted, attachment.ID)
	requireNoError(t, err)
	grantSecret, err := app.CreateMcpGrant(t.Context(), user, CreateMcpGrantInput{
		Name: "basic reader", Client: "test", Tier: model.TierBasic, AccountIDs: []string{account.ID},
	})
	requireNoError(t, err)
	basicReader, err := app.AuthenticateMcp(t.Context(), grantSecret.Token)
	requireNoError(t, err)
	_, err = app.DownloadAttachment(t.Context(), basicReader, attachment.ID)
	requireNoError(t, err)

	var initialCount int
	if err := app.store.DB().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM messages WHERE account_id = ?", account.ID).Scan(&initialCount); err != nil {
		t.Fatal(err)
	}
	app.syncAccountByID(t.Context(), account.ID, true)
	var repeatedCount int
	if err := app.store.DB().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM messages WHERE account_id = ?", account.ID).Scan(&repeatedCount); err != nil {
		t.Fatal(err)
	}
	if repeatedCount != initialCount {
		t.Fatalf("repeated sync created duplicates: %d -> %d", initialCount, repeatedCount)
	}

	old := formatTime(testEpoch.Add(-31 * 24 * time.Hour))
	if _, err := app.store.DB().ExecContext(t.Context(), "UPDATE messages SET content_at = ? WHERE account_id = ?", old, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DownloadAttachment(t.Context(), basicReader, attachment.ID); err == nil {
		t.Fatal("basic API token downloaded an attachment older than 30 days")
	}
	_, _ = app.store.DB().ExecContext(t.Context(), "UPDATE messages SET content_at = ? WHERE account_id = ?", formatTime(testEpoch.Add(-time.Hour)), account.ID)

	flag := true
	_, err = app.UpdateThread(t.Context(), user, detail.Thread.ID, UpdateThreadInput{IsFlagged: &flag})
	requireNoError(t, err)
	app.processMailOperations(t.Context())
	inbound, err := fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"INBOX", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(inbound.Messages) != 1 || !containsFlag(inbound.Messages[0].Flags, `\Flagged`) {
		t.Fatalf("remote flags were not updated: %+v", inbound.Messages)
	}

	var archiveID string
	if err := app.store.DB().QueryRowContext(t.Context(),
		"SELECT id FROM folders WHERE account_id = ? AND role = 'archive'", account.ID).Scan(&archiveID); err != nil {
		t.Fatal(err)
	}
	_, err = app.UpdateThread(t.Context(), user, detail.Thread.ID, UpdateThreadInput{FolderID: &archiveID})
	requireNoError(t, err)
	app.processMailOperations(t.Context())
	archive, err := fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Archive", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(archive.Messages) != 1 {
		t.Fatalf("remote archive messages = %d, want 1", len(archive.Messages))
	}
	app.syncAccountByID(t.Context(), account.ID, true)
	if synced, syncErr := app.accountConnection(t.Context(), account.ID); syncErr != nil {
		t.Fatalf("read sync state after archive move: %v", syncErr)
	} else if synced.LastSyncError != "" {
		t.Fatalf("sync after archive move failed: %s", synced.LastSyncError)
	}

	var trashID string
	if err := app.store.DB().QueryRowContext(t.Context(),
		"SELECT id FROM folders WHERE account_id = ? AND role = 'trash'", account.ID).Scan(&trashID); err != nil {
		t.Fatal(err)
	}
	localOnly := false
	_, err = app.UpdateThread(t.Context(), user, detail.Thread.ID, UpdateThreadInput{
		FolderID: &trashID, SyncToServer: &localOnly,
	})
	requireNoError(t, err)
	app.processMailOperations(t.Context())
	var pendingMoves int
	if err := app.store.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM mail_operations
		WHERE thread_id = ? AND kind = 'move' AND status IN ('pending', 'retry')`,
		detail.Thread.ID).Scan(&pendingMoves); err != nil {
		t.Fatal(err)
	}
	if pendingMoves != 0 {
		t.Fatalf("local-only delete queued %d server moves", pendingMoves)
	}
	trash, err := fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Trash", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(trash.Messages) != 0 {
		t.Fatalf("local-only delete changed remote trash: %+v", trash.Messages)
	}
	archive, err = fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Archive", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(archive.Messages) != 1 {
		t.Fatalf("local-only delete changed remote archive: %+v", archive.Messages)
	}

	_, err = app.RestoreThread(t.Context(), user, detail.Thread.ID)
	requireNoError(t, err)
	syncToServer := true
	_, err = app.UpdateThread(t.Context(), user, detail.Thread.ID, UpdateThreadInput{
		FolderID: &trashID, SyncToServer: &syncToServer,
	})
	requireNoError(t, err)
	app.processMailOperations(t.Context())
	trash, err = fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Trash", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(trash.Messages) != 1 {
		t.Fatalf("server delete did not move the remote message to trash: %+v", trash.Messages)
	}
	var remappedFolder string
	if err := app.store.DB().QueryRowContext(t.Context(), `SELECT mf.remote_name
		FROM message_remote mr JOIN mailbox_folders mf ON mf.folder_id = mr.folder_id
		WHERE mr.account_id = ?`, account.ID).Scan(&remappedFolder); err != nil {
		t.Fatalf("load remapped remote folder: %v", err)
	}
	if remappedFolder != "Trash" {
		t.Fatalf("remote mapping after move = %q, want Trash", remappedFolder)
	}
	restored, err := app.RestoreThread(t.Context(), user, detail.Thread.ID)
	requireNoError(t, err)
	if restored.Thread.FolderID != archiveID {
		t.Fatalf("restored folder = %q, want archive %q", restored.Thread.FolderID, archiveID)
	}
	app.processMailOperations(t.Context())
	trash, err = fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Trash", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(trash.Messages) != 0 {
		t.Fatalf("server trash still contains restored messages: %+v", trash.Messages)
	}
	archive, err = fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Archive", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(archive.Messages) != 1 {
		t.Fatalf("server archive messages after restore = %d, want 1", len(archive.Messages))
	}

	attachmentPayload := base64.StdEncoding.EncodeToString([]byte("outbound attachment"))
	item, err := app.Send(t.Context(), user, SendInput{
		AccountID: account.ID,
		To:        []model.Participant{{Name: "Maya", Address: "maya@example.test"}},
		Subject:   "Sent through SMTP", Body: "Hello from openmailx",
		IdempotencyKey: "send-real-smtp",
		Attachments:    []SendAttachmentInput{{Filename: "report.txt", MimeType: "text/plain", Data: attachmentPayload}},
	})
	requireNoError(t, err)
	if item.Status != "queued" {
		t.Fatalf("initial outbox status = %q, want queued", item.Status)
	}
	app.processOutbox(t.Context())
	delivered, _, err := app.loadOutboxItem(t.Context(), item.ID)
	requireNoError(t, err)
	if delivered.Status != "sent" {
		t.Fatalf("outbox status = %q, error = %q", delivered.Status, delivered.Error)
	}
	captured := fixture.smtp.captured()
	if len(captured) != 1 || captured[0].From != "hello@example.test" || len(captured[0].To) != 1 || captured[0].To[0] != "maya@example.test" {
		t.Fatalf("unexpected SMTP delivery: %+v", captured)
	}
	parsed, err := mailclient.ParseMessage(captured[0].Data, time.Time{})
	requireNoError(t, err)
	if parsed.Subject != "Sent through SMTP" || len(parsed.Attachments) != 1 || string(parsed.Attachments[0].Content) != "outbound attachment" {
		t.Fatalf("unexpected delivered MIME: %+v", parsed)
	}
	sent, err := fixture.backend.FetchFolder(t.Context(),
		mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
		"Sent", mailclient.FolderCursor{}, testEpoch.Add(-48*time.Hour), 20)
	requireNoError(t, err)
	if len(sent.Messages) != 1 {
		t.Fatalf("remote Sent messages = %d, want 1", len(sent.Messages))
	}
}

func TestSyncedRichMailPublishesRealtimeThreadUpdate(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	app.syncAccountByID(t.Context(), account.ID, true)
	if connection, connectionErr := app.accountConnection(t.Context(), account.ID); connectionErr != nil {
		t.Fatalf("read initial sync state: %v", connectionErr)
	} else if connection.LastSyncError != "" {
		t.Fatalf("initial sync failed: %s", connection.LastSyncError)
	}

	history, _, unsubscribe := app.Events().Subscribe(ownerID(user), 0)
	var afterID uint64
	if len(history) > 0 {
		afterID = history[len(history)-1].ID
	}
	unsubscribe()
	_, events, unsubscribe := app.Events().Subscribe(ownerID(user), afterID)
	defer unsubscribe()

	raw := strings.Join([]string{
		"From: Maya Lin <maya@example.test>",
		"To: Aster Studio <hello@example.test>",
		"Subject: Realtime rich mail",
		"Date: Sat, 19 Dec 2026 08:00:00 +0000",
		"Message-ID: <realtime-43@example.test>",
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=utf-8",
		"",
		`<p>Hello <strong>Aster</strong></p><p>Review <a href="https://example.test/plan">the plan</a></p>`,
		`<script>alert(1)</script><img src="x" onerror="alert(2)">`,
	}, "\r\n")
	lastUID := fixture.inbox.Messages[len(fixture.inbox.Messages)-1].Uid
	fixture.inbox.Messages = append(fixture.inbox.Messages, &memory.Message{
		Uid: lastUID + 1, Date: testEpoch, Flags: []string{}, Size: uint32(len(raw)), Body: []byte(raw),
	})
	app.syncAccountByID(t.Context(), account.ID, true)

	var update map[string]any
	timeout := time.After(2 * time.Second)
	for update == nil {
		select {
		case event := <-events:
			if event.Type != "thread.updated" {
				continue
			}
			payload, ok := event.Data.(map[string]any)
			if !ok {
				continue
			}
			if _, ok := payload["messageId"]; ok {
				update = payload
			}
		case <-timeout:
			t.Fatal("new mail did not publish thread.updated")
		}
	}
	threadID, _ := update["threadId"].(string)
	messageID, _ := update["messageId"].(string)
	detail, err := app.GetThread(t.Context(), user, threadID)
	requireNoError(t, err)
	if len(detail.Messages) != 1 || detail.Messages[0].ID != messageID || detail.Messages[0].Subject != "Realtime rich mail" {
		t.Fatalf("synced message = %+v", detail.Messages)
	}
	message := detail.Messages[0]
	if message.Body != "Hello Aster\n\nReview the plan" {
		t.Fatalf("synced plain fallback = %q", message.Body)
	}
	if !strings.Contains(message.BodyHTML, "<strong>Aster</strong>") ||
		!strings.Contains(message.BodyHTML, `href="https://example.test/plan"`) {
		t.Fatalf("synced rich HTML = %q", message.BodyHTML)
	}
	for _, forbidden := range []string{"script", "alert(", "onerror"} {
		if strings.Contains(message.BodyHTML, forbidden) {
			t.Fatalf("synced HTML kept %q: %s", forbidden, message.BodyHTML)
		}
	}
}

func TestRealtimeIDLEWaitStopsOnContextCancel(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := fixture.backend.WaitForMail(
			ctx,
			mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
			mailclient.Credentials{IMAPUsername: testMailUsername, IMAPPassword: testMailPassword},
			"INBOX",
		)
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after canceling the IDLE wait")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("IDLE wait did not stop after context cancellation")
	}
}

func TestIMAPAccountSupportsImplicitTLSAndDisconnect(t *testing.T) {
	fixture := newProtocolFixture(t, true)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	account, _, err := app.CreateIMAPAccount(t.Context(), app.UserPrincipal(), fixture.input(testMailPassword, true))
	requireNoError(t, err)
	connection, err := app.DisconnectIMAPAccount(t.Context(), app.UserPrincipal(), account.ID)
	requireNoError(t, err)
	if connection.Enabled || connection.SyncState != "disconnected" {
		t.Fatalf("connection was not disconnected: %+v", connection)
	}
	if _, err := app.RequestAccountSync(t.Context(), app.UserPrincipal(), account.ID); err == nil {
		t.Fatal("disconnected account accepted a sync request")
	}
}

func TestMailBackendVerifiesAndSendsWithXOAuth2(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	config := mailclient.Config{
		IMAP: mailclient.Endpoint{Host: fixture.imapHost, Port: fixture.imapPort, Security: mailclient.SecuritySTARTTLS},
		SMTP: mailclient.Endpoint{Host: fixture.smtpHost, Port: fixture.smtpPort, Security: mailclient.SecuritySTARTTLS},
	}
	credentials := mailclient.Credentials{
		IMAPUsername: testMailUsername,
		SMTPUsername: testMailUsername,
		OAuth: &mailclient.OAuthCredentials{
			Provider: "gmail", Subject: "subject-1", Email: "hello@example.test",
			AccessToken: testOAuthAccessToken, RefreshToken: "refresh-token",
			ExpiresAt: time.Now().Add(time.Hour),
		},
	}
	requireNoError(t, fixture.backend.Verify(t.Context(), config, credentials))
	folders, err := fixture.backend.ListFolders(t.Context(), config.IMAP, credentials)
	requireNoError(t, err)
	if len(folders) == 0 {
		t.Fatal("XOAUTH2 IMAP listing returned no folders")
	}
	raw, err := mailclient.BuildMessage(mailclient.OutgoingMessage{
		From:    mailclient.Address{Address: "hello@example.test"},
		To:      []mailclient.Address{{Address: "maya@example.test"}},
		Subject: "OAuth send", Body: "Delivered with XOAUTH2", Date: testEpoch,
	})
	requireNoError(t, err)
	result, err := fixture.backend.Send(t.Context(), config.SMTP, credentials, "hello@example.test", []string{"maya@example.test"}, raw)
	requireNoError(t, err)
	if !result.Accepted || len(fixture.smtp.captured()) != 1 {
		t.Fatalf("XOAUTH2 SMTP result = %+v, captured = %d", result, len(fixture.smtp.captured()))
	}

	credentials.OAuth.AccessToken = "wrong-token"
	err = fixture.backend.Verify(t.Context(), config, credentials)
	var stageErr *mailclient.StageError
	if !errors.As(err, &stageErr) || stageErr.Stage != "imap" {
		t.Fatalf("wrong OAuth token verification = %v, want IMAP stage error", err)
	}
}

func TestSMTPDataRejectionRemainsSafelyRetryable(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()
	account, _, err := app.CreateIMAPAccount(t.Context(), user, fixture.input(testMailPassword, false))
	requireNoError(t, err)
	fixture.smtp.rejectData(errors.New("temporary message rejection"))

	item, err := app.Send(t.Context(), user, SendInput{
		AccountID: account.ID,
		To:        []model.Participant{{Address: "maya@example.test"}},
		Subject:   "Rejected before acceptance", Body: "This delivery is safe to retry.",
		IdempotencyKey: "smtp-definite-rejection",
	})
	requireNoError(t, err)
	app.processOutbox(t.Context())
	stored, _, err := app.loadOutboxItem(t.Context(), item.ID)
	requireNoError(t, err)
	if stored.Status != "retry" || stored.Attempts != 1 {
		t.Fatalf("outbox after SMTP DATA rejection = %+v, want retry after one attempt", stored)
	}
	if captured := fixture.smtp.captured(); len(captured) != 0 {
		t.Fatalf("rejected SMTP DATA was recorded as accepted: %+v", captured)
	}
}

func containsFlag(flags []string, want string) bool {
	for _, flag := range flags {
		if strings.EqualFold(flag, want) {
			return true
		}
	}
	return false
}

type credentialBackend struct {
	Backend  *memory.Backend
	username string
	password string
}

func (b *credentialBackend) Login(_ *imapv1.ConnInfo, username, password string) (backend.User, error) {
	if username != b.username || password != b.password {
		return nil, errors.New("invalid credentials")
	}
	return b.Backend.Login(nil, "username", "password")
}

type moveBackend struct {
	Backend backend.Backend
}

func (b *moveBackend) Login(info *imapv1.ConnInfo, username, password string) (backend.User, error) {
	user, err := b.Backend.Login(info, username, password)
	if err != nil {
		return nil, err
	}
	return &moveUser{User: user}, nil
}

type moveUser struct {
	backend.User
}

func (u *moveUser) GetMailbox(name string) (backend.Mailbox, error) {
	box, err := u.User.GetMailbox(name)
	if err != nil {
		return nil, err
	}
	return &moveMailbox{Mailbox: box, user: u.User}, nil
}

type moveMailbox struct {
	backend.Mailbox
	user backend.User
}

func (m *moveMailbox) MoveMessages(uid bool, seqset *imapv1.SeqSet, destination string) error {
	if _, err := m.user.GetMailbox(destination); err != nil {
		return err
	}
	if err := m.CopyMessages(uid, seqset, destination); err != nil {
		return err
	}
	if err := m.UpdateMessagesFlags(uid, seqset, imapv1.AddFlags, []string{imapv1.DeletedFlag}); err != nil {
		return err
	}
	return m.Expunge()
}

type capturedMessage struct {
	From string
	To   []string
	Data []byte
}

type captureSMTPBackend struct {
	mu       sync.Mutex
	username string
	password string
	messages []capturedMessage
	dataErr  error
}

func (b *captureSMTPBackend) NewSession(_ *gosmtp.Conn) (gosmtp.Session, error) {
	return &captureSMTPSession{backend: b}, nil
}

func (b *captureSMTPBackend) captured() []capturedMessage {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]capturedMessage(nil), b.messages...)
}

func (b *captureSMTPBackend) rejectData(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dataErr = err
}

type captureSMTPSession struct {
	backend *captureSMTPBackend
	auth    bool
	from    string
	to      []string
}

func (s *captureSMTPSession) AuthMechanisms() []string {
	return []string{sasl.Plain, "XOAUTH2"}
}

func (s *captureSMTPSession) Auth(mechanism string) (sasl.Server, error) {
	if mechanism == "XOAUTH2" {
		return newTestXOAuth2Server(func(username, accessToken string) error {
			if (username != s.backend.username && username != "hello@example.test") ||
				(accessToken != testOAuthAccessToken && accessToken != testRefreshedOAuthAccessToken) {
				return errors.New("invalid OAuth credentials")
			}
			s.auth = true
			return nil
		}), nil
	}
	if mechanism != sasl.Plain {
		return nil, errors.New("unsupported mechanism")
	}
	return sasl.NewPlainServer(func(_, username, password string) error {
		if username != s.backend.username || password != s.backend.password {
			return errors.New("invalid credentials")
		}
		s.auth = true
		return nil
	}), nil
}

type testXOAuth2Server struct {
	authenticate func(username, accessToken string) error
	done         bool
}

func newTestXOAuth2Server(authenticate func(username, accessToken string) error) sasl.Server {
	return &testXOAuth2Server{authenticate: authenticate}
}

func (s *testXOAuth2Server) Next(response []byte) (challenge []byte, done bool, err error) {
	if s.done {
		return nil, true, sasl.ErrUnexpectedClientResponse
	}
	if response == nil {
		return []byte{}, false, nil
	}
	s.done = true
	parts := strings.Split(string(response), "\x01")
	if len(parts) < 3 || !strings.HasPrefix(parts[0], "user=") || !strings.HasPrefix(parts[1], "auth=Bearer ") {
		return nil, true, errors.New("invalid XOAUTH2 payload")
	}
	username := strings.TrimPrefix(parts[0], "user=")
	accessToken := strings.TrimPrefix(parts[1], "auth=Bearer ")
	if err := s.authenticate(username, accessToken); err != nil {
		return nil, true, err
	}
	return nil, true, nil
}

func (s *captureSMTPSession) Mail(from string, _ *gosmtp.MailOptions) error {
	if !s.auth {
		return gosmtp.ErrAuthRequired
	}
	s.from = from
	return nil
}

func (s *captureSMTPSession) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	if !s.auth {
		return gosmtp.ErrAuthRequired
	}
	s.to = append(s.to, to)
	return nil
}

func (s *captureSMTPSession) Data(reader io.Reader) error {
	if !s.auth {
		return gosmtp.ErrAuthRequired
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	s.backend.mu.Lock()
	if s.backend.dataErr != nil {
		err := s.backend.dataErr
		s.backend.mu.Unlock()
		return err
	}
	s.backend.messages = append(s.backend.messages, capturedMessage{
		From: s.from, To: append([]string(nil), s.to...), Data: data,
	})
	s.backend.mu.Unlock()
	s.from = ""
	s.to = nil
	return nil
}

func (s *captureSMTPSession) Reset() {
	s.from = ""
	s.to = nil
}

func (s *captureSMTPSession) Logout() error {
	return nil
}

func testServerCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate test certificate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create test certificate: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyBytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal test key: %v", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes})
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("load test key pair: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certPEM) {
		t.Fatal("append test CA")
	}
	return certificate, pool
}
