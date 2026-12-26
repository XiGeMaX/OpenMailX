package mailclient

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type pop3TestServer struct {
	listener      net.Listener
	tlsConfig     *tls.Config
	implicitTLS   bool
	startTLS      bool
	uidlSupported bool
	username      string
	password      string
	uidls         []string
	messages      []string
	leaf          *x509.Certificate

	mu      sync.Mutex
	deleted map[int]bool
}

func newPOP3TestServer(t *testing.T, implicitTLS, startTLS, uidlSupported bool) *pop3TestServer {
	t.Helper()
	certificate, leaf := pop3TestCertificate(t)
	server := &pop3TestServer{
		tlsConfig:     &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12},
		implicitTLS:   implicitTLS,
		startTLS:      startTLS,
		uidlSupported: uidlSupported,
		username:      "pop3-user",
		password:      "pop3-app-password",
		uidls:         []string{"uid-one@example.test", "uid-two@example.test"},
		messages: []string{
			"From: sender@example.test\r\nTo: pop3-user@example.test\r\nSubject: First POP3 message\r\nMessage-ID: <pop3-1@example.test>\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\n\r\nHello over POP3.\r\n.Leading dot line\r\n",
			"From: sender@example.test\r\nTo: pop3-user@example.test\r\nSubject: Second POP3 message\r\nMessage-ID: <pop3-2@example.test>\r\nDate: Tue, 03 Jan 2006 15:04:05 -0700\r\n\r\nSecond body.\r\n",
		},
		deleted: make(map[int]bool),
		leaf:    leaf,
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for POP3: %v", err)
	}
	if implicitTLS {
		listener = tls.NewListener(listener, server.tlsConfig)
	}
	server.listener = listener
	t.Cleanup(func() { _ = listener.Close() })
	go server.serve()
	return server
}

func pop3TestCertificate(t *testing.T) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate POP3 test key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create POP3 test certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse POP3 test certificate: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, leaf
}

func (s *pop3TestServer) endpoint() Endpoint {
	host, portText, _ := net.SplitHostPort(s.listener.Addr().String())
	port := 0
	_, _ = fmt.Sscanf(portText, "%d", &port)
	security := SecurityTLS
	if !s.implicitTLS {
		security = SecuritySTARTTLS
	}
	return Endpoint{Host: host, Port: port, Security: security}
}

func (s *pop3TestServer) backend() *Backend {
	pool := x509.NewCertPool()
	pool.AddCert(s.leaf)
	return &Backend{TLSConfig: func(string) *tls.Config {
		return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}}
}

func (s *pop3TestServer) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *pop3TestServer) handle(conn net.Conn) {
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
		line = strings.TrimRight(line, "\r\n")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			reply("-ERR empty command")
			continue
		}
		command := strings.ToUpper(fields[0])
		switch command {
		case "STLS":
			if !s.startTLS || s.implicitTLS {
				reply("-ERR STLS not available")
				continue
			}
			reply("+OK Begin TLS negotiation")
			tlsConn := tls.Server(conn, s.tlsConfig)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			reader = bufio.NewReader(conn)
			writer = bufio.NewWriter(conn)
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
			reply(fmt.Sprintf("+OK %d %d", len(s.messages), 2048))
		case "UIDL":
			if !authenticated {
				reply("-ERR not authenticated")
				continue
			}
			if !s.uidlSupported {
				reply("-ERR UIDL not supported")
				continue
			}
			reply("+OK")
			for index, uidl := range s.uidls {
				reply(fmt.Sprintf("%d %s", index+1, uidl))
			}
			reply(".")
		case "RETR":
			if !authenticated || len(fields) < 2 {
				reply("-ERR not authenticated")
				continue
			}
			var index int
			_, _ = fmt.Sscanf(fields[1], "%d", &index)
			if index < 1 || index > len(s.messages) {
				reply("-ERR no such message")
				continue
			}
			reply("+OK message follows")
			for _, messageLine := range strings.SplitAfter(s.messages[index-1], "\n") {
				if messageLine == "" {
					continue
				}
				if strings.HasPrefix(messageLine, ".") {
					messageLine = "." + messageLine
				}
				_, _ = writer.WriteString(messageLine)
			}
			if !strings.HasSuffix(s.messages[index-1], "\n") {
				_, _ = writer.WriteString("\r\n")
			}
			_, _ = writer.WriteString(".\r\n")
			_ = writer.Flush()
		case "DELE":
			if !authenticated || len(fields) < 2 {
				reply("-ERR not authenticated")
				continue
			}
			var index int
			_, _ = fmt.Sscanf(fields[1], "%d", &index)
			if index < 1 || index > len(s.messages) {
				reply("-ERR no such message")
				continue
			}
			s.mu.Lock()
			s.deleted[index] = true
			s.mu.Unlock()
			reply("+OK message deleted")
		case "RSET":
			s.mu.Lock()
			s.deleted = make(map[int]bool)
			s.mu.Unlock()
			reply("+OK")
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

func pop3TestCredentials() Credentials {
	return Credentials{POP3Username: "pop3-user", POP3Password: "pop3-app-password"}
}

func TestPOP3SessionListsRetrievesAndDeletesMessages(t *testing.T) {
	server := newPOP3TestServer(t, true, false, true)
	backend := server.backend()
	ctx := context.Background()
	session, err := backend.OpenPOP3(ctx, server.endpoint(), pop3TestCredentials())
	if err != nil {
		t.Fatalf("open POP3 session: %v", err)
	}
	count, size, err := session.Stat()
	if err != nil || count != 2 || size != 2048 {
		t.Fatalf("POP3 STAT = %d %d %v", count, size, err)
	}
	messages, err := session.UIDL()
	if err != nil || len(messages) != 2 || messages[0].UIDL != "uid-one@example.test" || messages[1].Index != 2 {
		t.Fatalf("POP3 UIDL = %+v %v", messages, err)
	}
	raw, err := session.Retrieve(1)
	if err != nil {
		t.Fatalf("POP3 RETR: %v", err)
	}
	if !strings.Contains(string(raw), ".Leading dot line") || strings.Contains(string(raw), "\r\n..Leading") {
		t.Fatalf("POP3 RETR dot-stuffing was not removed: %q", raw)
	}
	if err := session.Delete(2); err != nil {
		t.Fatalf("POP3 DELE: %v", err)
	}
	if err := session.Reset(); err != nil {
		t.Fatalf("POP3 RSET: %v", err)
	}
	if err := session.Noop(); err != nil {
		t.Fatalf("POP3 NOOP: %v", err)
	}
	if err := session.Quit(); err != nil {
		t.Fatalf("POP3 QUIT: %v", err)
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	if len(server.deleted) != 0 {
		t.Fatalf("RSET did not clear deletion marks: %v", server.deleted)
	}
}

func TestPOP3SessionSupportsSTARTTLS(t *testing.T) {
	server := newPOP3TestServer(t, false, true, true)
	backend := server.backend()
	session, err := backend.OpenPOP3(context.Background(), server.endpoint(), pop3TestCredentials())
	if err != nil {
		t.Fatalf("open STARTTLS POP3 session: %v", err)
	}
	if _, err := session.UIDL(); err != nil {
		t.Fatalf("POP3 UIDL over STARTTLS: %v", err)
	}
	if err := session.Quit(); err != nil {
		t.Fatalf("quit STARTTLS POP3 session: %v", err)
	}
}

func TestPOP3SessionRejectsWrongPassword(t *testing.T) {
	server := newPOP3TestServer(t, true, false, true)
	backend := server.backend()
	credentials := pop3TestCredentials()
	credentials.POP3Password = "wrong-password"
	if _, err := backend.OpenPOP3(context.Background(), server.endpoint(), credentials); err == nil {
		t.Fatal("wrong POP3 password was accepted")
	}
}

func TestPOP3SessionReportsUnsupportedUIDL(t *testing.T) {
	server := newPOP3TestServer(t, true, false, false)
	backend := server.backend()
	session, err := backend.OpenPOP3(context.Background(), server.endpoint(), pop3TestCredentials())
	if err != nil {
		t.Fatalf("open POP3 session: %v", err)
	}
	defer session.Close()
	if _, err := session.UIDL(); !errors.Is(err, ErrPOP3UIDLUnsupported) {
		t.Fatalf("UIDL error = %v, want ErrPOP3UIDLUnsupported", err)
	}
}

func TestVerifyPOP3ReportsPOP3Stage(t *testing.T) {
	server := newPOP3TestServer(t, true, false, true)
	backend := server.backend()
	credentials := pop3TestCredentials()
	credentials.POP3Password = "wrong-password"
	err := backend.VerifyPOP3(context.Background(), Config{POP3: server.endpoint()}, credentials)
	var stageErr *StageError
	if !errors.As(err, &stageErr) || stageErr.Stage != "pop3" {
		t.Fatalf("VerifyPOP3 error = %v, want pop3 stage error", err)
	}
}
