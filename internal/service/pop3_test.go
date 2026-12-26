package service

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
)

type testPOP3Message struct {
	uidl string
	raw  string
}

type testPOP3Server struct {
	listener net.Listener
	username string
	password string

	mu       sync.Mutex
	messages []testPOP3Message
}

func newTestPOP3Server(t *testing.T, certificate tls.Certificate) *testPOP3Server {
	t.Helper()
	rawListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for POP3: %v", err)
	}
	server := &testPOP3Server{
		listener: tls.NewListener(rawListener, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}),
		username: "pop3-user",
		password: "pop3-app-password",
	}
	t.Cleanup(func() { _ = server.listener.Close() })
	go server.serve()
	return server
}

func (s *testPOP3Server) port() int {
	return s.listener.Addr().(*net.TCPAddr).Port
}

func (s *testPOP3Server) addMessage(uidl, messageID, subject string, date time.Time) {
	raw := fmt.Sprintf(
		"From: Sender <sender@example.test>\r\nTo: pop3-user@example.test\r\nSubject: %s\r\nMessage-ID: <%s>\r\nDate: %s\r\n\r\nBody for %s.\r\n",
		subject, messageID, date.Format(time.RFC1123Z), subject,
	)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, testPOP3Message{uidl: uidl, raw: raw})
}

func (s *testPOP3Server) snapshot() []testPOP3Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]testPOP3Message(nil), s.messages...)
}

func (s *testPOP3Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *testPOP3Server) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	reply := func(line string) {
		_, _ = writer.WriteString(line + "\r\n")
		_ = writer.Flush()
	}
	reply("+OK OpenMailX test POP3 server ready")
	authenticated := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fields := strings.Fields(strings.TrimRight(line, "\r\n"))
		if len(fields) == 0 {
			reply("-ERR empty command")
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "USER":
			if len(fields) < 2 || fields[1] != s.username {
				reply("-ERR no such user")
				continue
			}
			reply("+OK password required")
		case "PASS":
			if len(fields) < 2 || fields[1] != s.password {
				reply("-ERR authentication failed")
				continue
			}
			authenticated = true
			reply("+OK logged in")
		case "STAT":
			if !authenticated {
				reply("-ERR not authenticated")
				continue
			}
			messages := s.snapshot()
			reply(fmt.Sprintf("+OK %d %d", len(messages), 1024))
		case "UIDL":
			if !authenticated {
				reply("-ERR not authenticated")
				continue
			}
			reply("+OK")
			for index, message := range s.snapshot() {
				reply(fmt.Sprintf("%d %s", index+1, message.uidl))
			}
			reply(".")
		case "RETR":
			if !authenticated || len(fields) < 2 {
				reply("-ERR not authenticated")
				continue
			}
			var index int
			_, _ = fmt.Sscanf(fields[1], "%d", &index)
			messages := s.snapshot()
			if index < 1 || index > len(messages) {
				reply("-ERR no such message")
				continue
			}
			reply("+OK message follows")
			for _, messageLine := range strings.SplitAfter(messages[index-1].raw, "\n") {
				if messageLine == "" {
					continue
				}
				if strings.HasPrefix(messageLine, ".") {
					messageLine = "." + messageLine
				}
				_, _ = writer.WriteString(messageLine)
			}
			_, _ = writer.WriteString(".\r\n")
			_ = writer.Flush()
		case "NOOP":
			reply("+OK")
		case "QUIT":
			reply("+OK bye")
			return
		default:
			reply("-ERR unknown command")
		}
	}
}

func pop3ConnectionInput(server *testPOP3Server, fixture *protocolFixture) IMAPConnectionInput {
	return IMAPConnectionInput{
		Name: "POP3 Mail", Email: "pop3-user@example.test", Accent: "#2563d9",
		ReceiveProtocol: "pop3",
		POP3Host:        "127.0.0.1", POP3Port: server.port(), POP3Security: mailclient.SecurityTLS,
		POP3Username: "pop3-user", POP3Password: "pop3-app-password",
		SMTPHost: fixture.smtpHost, SMTPPort: fixture.smtpPort, SMTPSecurity: mailclient.SecuritySTARTTLS,
		SMTPUsername: testMailUsername, SMTPPassword: testMailPassword,
	}
}

func TestPOP3AccountConnectsAndSyncsInbox(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	server := newTestPOP3Server(t, fixture.certificate)
	server.addMessage("uid-one@example.test", "pop3-one@example.test", "First POP3 message", testEpoch.Add(-2*time.Hour))
	// A message older than the initial window stays on the server and is only
	// remembered by UIDL.
	server.addMessage("uid-old@example.test", "pop3-old@example.test", "Old POP3 message", testEpoch.Add(-90*24*time.Hour))
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()

	input := pop3ConnectionInput(server, fixture)
	result, err := app.TestIMAPConnection(t.Context(), user, ConnectionTestInput{IMAPConnectionInput: input})
	requireNoError(t, err)
	if !result.OK || result.POP3 == false || result.IMAP || !result.SMTP {
		t.Fatalf("POP3 connection test result = %+v", result)
	}

	account, connection, err := app.CreateIMAPAccount(t.Context(), user, input)
	requireNoError(t, err)
	if connection.ReceiveProtocol() != "pop3" || connection.POP3Host != "127.0.0.1" || connection.POP3Username != "pop3-user" {
		t.Fatalf("POP3 connection = %+v", connection)
	}
	if connection.IMAPHost != "" || connection.IMAPPort != 0 {
		t.Fatalf("POP3 connection unexpectedly carries IMAP settings: %+v", connection)
	}
	if account.Capabilities == nil || len(account.Capabilities) != 1 || account.Capabilities[0] != "mail" {
		t.Fatalf("POP3 account capabilities = %v", account.Capabilities)
	}

	app.syncAccountByID(t.Context(), account.ID, true)
	threads, err := app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(threads.Items) != 1 {
		t.Fatalf("threads after first POP3 sync = %d, want 1", len(threads.Items))
	}

	// Syncing again does not duplicate already downloaded messages.
	app.syncAccountByID(t.Context(), account.ID, true)
	threads, err = app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(threads.Items) != 1 {
		t.Fatalf("threads after repeated POP3 sync = %d, want 1", len(threads.Items))
	}

	// New mail on the server is picked up by the next poll.
	server.addMessage("uid-two@example.test", "pop3-two@example.test", "Second POP3 message", testEpoch.Add(-time.Hour))
	app.syncAccountByID(t.Context(), account.ID, true)
	threads, err = app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(threads.Items) != 2 {
		t.Fatalf("threads after new POP3 mail = %d, want 2", len(threads.Items))
	}
	var stored int
	if err := app.store.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM pop3_messages WHERE account_id = ?`, account.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 3 {
		t.Fatalf("pop3_messages rows = %d, want 3 (two imported messages and the remembered old UIDL)", stored)
	}
}

func TestPOP3AccountRejectsWrongPasswordAndMicrosoftHosts(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	server := newTestPOP3Server(t, fixture.certificate)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()

	input := pop3ConnectionInput(server, fixture)
	input.POP3Password = "wrong-password"
	_, _, err := app.CreateIMAPAccount(t.Context(), user, input)
	requireErrorCode(t, err, "MAIL_CONNECTION_FAILED")

	input = pop3ConnectionInput(server, fixture)
	input.POP3Host = "outlook.office365.com"
	_, _, err = app.CreateIMAPAccount(t.Context(), user, input)
	requireErrorCode(t, err, "MICROSOFT_DEVICE_CODE_ONLY")
}

func TestPOP3AccountUpdateKeepsStoredPassword(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	server := newTestPOP3Server(t, fixture.certificate)
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()

	input := pop3ConnectionInput(server, fixture)
	account, _, err := app.CreateIMAPAccount(t.Context(), user, input)
	requireNoError(t, err)

	update := input
	update.POP3Password = ""
	update.SMTPPassword = ""
	update.Name = "POP3 Mail Updated"
	updated, connection, err := app.UpdateIMAPConnection(t.Context(), user, account.ID, update)
	requireNoError(t, err)
	if updated.Name != "POP3 Mail Updated" || connection.ReceiveProtocol() != "pop3" || connection.POP3Host != "127.0.0.1" {
		t.Fatalf("updated POP3 connection = %+v %+v", updated, connection)
	}
}

func TestPOP3WritebackStaysLocal(t *testing.T) {
	fixture := newProtocolFixture(t, false)
	server := newTestPOP3Server(t, fixture.certificate)
	server.addMessage("uid-one@example.test", "pop3-one@example.test", "First POP3 message", testEpoch.Add(-2*time.Hour))
	app := newTestService(t, false)
	app.mailBackend = fixture.backend
	user := app.UserPrincipal()

	account, _, err := app.CreateIMAPAccount(t.Context(), user, pop3ConnectionInput(server, fixture))
	requireNoError(t, err)
	app.syncAccountByID(t.Context(), account.ID, true)
	threads, err := app.ListThreads(t.Context(), user, ThreadListInput{AccountID: account.ID, Limit: 100})
	requireNoError(t, err)
	if len(threads.Items) != 1 {
		t.Fatalf("threads after POP3 sync = %d, want 1", len(threads.Items))
	}
	read := true
	detail, err := app.UpdateThread(t.Context(), user, threads.Items[0].ID, UpdateThreadInput{IsRead: &read})
	requireNoError(t, err)
	if !detail.Thread.IsRead {
		t.Fatal("POP3 thread read state was not updated locally")
	}
	var queued int
	if err := app.store.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM mail_operations WHERE account_id = ?`, account.ID).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 0 {
		t.Fatalf("POP3 thread update queued %d remote writebacks, want 0", queued)
	}
}
