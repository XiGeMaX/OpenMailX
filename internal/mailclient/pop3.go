package mailclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	pop3CommandTimeout  = 25 * time.Second
	pop3RetrieveTimeout = 2 * time.Minute
	maxPOP3LineLength   = 8 << 10
	maxPOP3UIDLBytes    = 4 << 20
)

// ErrPOP3UIDLUnsupported reports a POP3 server that does not implement the
// optional UIDL command. OpenMailX needs UIDL for incremental synchronization
// and does not guess message identity without it.
var ErrPOP3UIDLUnsupported = errors.New("POP3 server does not support UIDL")

// POP3Message identifies one message on a POP3 server by its session index
// and its persistent unique-id listing.
type POP3Message struct {
	Index int
	UIDL  string
}

// POP3Session is an authenticated POP3 connection. POP3 exposes a single
// inbox with no server-side folders or flags; callers retrieve messages with
// Retrieve and acknowledge them with Quit.
type POP3Session struct {
	conn   net.Conn
	reader *bufio.Reader
	stop   func()
	closed bool
}

// VerifyPOP3 checks POP3 login and SMTP submission for an account that
// receives mail over POP3.
func (b *Backend) VerifyPOP3(ctx context.Context, config Config, credentials Credentials) error {
	session, err := b.openPOP3(ctx, config.POP3, credentials)
	if err != nil {
		return &StageError{Stage: "pop3", Err: err}
	}
	if _, _, err := session.Stat(); err != nil {
		session.Close()
		return &StageError{Stage: "pop3", Err: err}
	}
	if err := session.Quit(); err != nil {
		session.Close()
		return &StageError{Stage: "pop3", Err: err}
	}
	if err := b.verifySMTP(ctx, config.SMTP, credentials); err != nil {
		return &StageError{Stage: "smtp", Err: err}
	}
	return nil
}

// OpenPOP3 connects and authenticates to a POP3 server. The caller owns the
// returned session and must Close or Quit it.
func (b *Backend) OpenPOP3(ctx context.Context, endpoint Endpoint, credentials Credentials) (*POP3Session, error) {
	return b.openPOP3(ctx, endpoint, credentials)
}

func (b *Backend) openPOP3(ctx context.Context, endpoint Endpoint, credentials Credentials) (*POP3Session, error) {
	conn, err := dialMailServer(ctx, endpoint, credentials.Proxy)
	if err != nil {
		return nil, fmt.Errorf("connecting to POP3 server: %w", err)
	}
	stop := watchConnection(ctx, conn)
	fail := func(err error) (*POP3Session, error) {
		stop()
		_ = conn.Close()
		return nil, err
	}
	if endpoint.Security == SecurityTLS {
		tlsConn := tls.Client(conn, b.tlsConfig(endpoint.Host))
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fail(fmt.Errorf("negotiating POP3 TLS: %w", err))
		}
		conn = tlsConn
	}
	session := &POP3Session{conn: conn, reader: bufio.NewReader(conn), stop: stop}
	if _, err := session.readStatus(); err != nil {
		return fail(fmt.Errorf("reading POP3 greeting: %w", err))
	}
	if endpoint.Security == SecuritySTARTTLS {
		if _, err := session.command("STLS"); err != nil {
			return fail(fmt.Errorf("negotiating POP3 STARTTLS: %w", err))
		}
		tlsConn := tls.Client(conn, b.tlsConfig(endpoint.Host))
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fail(fmt.Errorf("negotiating POP3 STARTTLS: %w", err))
		}
		conn = tlsConn
		session.conn = tlsConn
		session.reader = bufio.NewReader(tlsConn)
	}
	if err := session.authenticate(credentials); err != nil {
		return fail(fmt.Errorf("authenticating to POP3 server: %w", err))
	}
	return session, nil
}

func (s *POP3Session) authenticate(credentials Credentials) error {
	if credentials.OAuth != nil {
		return errors.New("POP3 receive connections use password credentials")
	}
	username := credentials.POP3Username
	password := credentials.POP3Password
	if strings.TrimSpace(username) == "" || password == "" {
		return errors.New("POP3 username or password is missing")
	}
	if strings.ContainsAny(username, "\r\n") || strings.ContainsAny(password, "\r\n") {
		return errors.New("POP3 credentials contain invalid characters")
	}
	if _, err := s.command("USER %s", username); err != nil {
		return err
	}
	if _, err := s.command("PASS %s", password); err != nil {
		return err
	}
	return nil
}

// Stat returns the number of messages and the total size in octets.
func (s *POP3Session) Stat() (int, int, error) {
	line, err := s.command("STAT")
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return 0, 0, errors.New("unexpected POP3 STAT response")
	}
	count, countErr := strconv.Atoi(fields[1])
	size, sizeErr := strconv.Atoi(fields[2])
	if countErr != nil || sizeErr != nil || count < 0 || size < 0 {
		return 0, 0, errors.New("unexpected POP3 STAT response")
	}
	return count, size, nil
}

// UIDL returns the unique-id listing for every message currently in the
// mailbox.
func (s *POP3Session) UIDL() ([]POP3Message, error) {
	if _, err := s.command("UIDL"); err != nil {
		var statusErr *pop3StatusError
		if errors.As(err, &statusErr) {
			return nil, ErrPOP3UIDLUnsupported
		}
		return nil, err
	}
	body, err := s.readMultiline(maxPOP3UIDLBytes, pop3CommandTimeout)
	if err != nil {
		return nil, err
	}
	var messages []POP3Message
	for _, rawLine := range strings.Split(string(body), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, errors.New("unexpected POP3 UIDL response")
		}
		index, parseErr := strconv.Atoi(fields[0])
		if parseErr != nil || index < 1 {
			return nil, errors.New("unexpected POP3 UIDL response")
		}
		messages = append(messages, POP3Message{Index: index, UIDL: fields[1]})
	}
	return messages, nil
}

// Retrieve downloads the full message at the given session index.
func (s *POP3Session) Retrieve(index int) ([]byte, error) {
	if index < 1 {
		return nil, errors.New("POP3 message index is invalid")
	}
	if _, err := s.command("RETR %d", index); err != nil {
		return nil, err
	}
	return s.readMultiline(maxRawMessageSize, pop3RetrieveTimeout)
}

// Delete marks the message at the given session index for deletion. The
// deletion only takes effect when the session ends with Quit.
func (s *POP3Session) Delete(index int) error {
	if index < 1 {
		return errors.New("POP3 message index is invalid")
	}
	_, err := s.command("DELE %d", index)
	return err
}

// Reset cancels any deletion marks in the current session.
func (s *POP3Session) Reset() error {
	_, err := s.command("RSET")
	return err
}

// Noop keeps the session alive.
func (s *POP3Session) Noop() error {
	_, err := s.command("NOOP")
	return err
}

// Quit ends the session and commits deletion marks.
func (s *POP3Session) Quit() error {
	if s.closed {
		return nil
	}
	_, err := s.command("QUIT")
	s.Close()
	return err
}

// Close drops the connection without committing deletion marks.
func (s *POP3Session) Close() {
	if s.closed {
		return
	}
	s.closed = true
	if s.stop != nil {
		s.stop()
	}
	_ = s.conn.Close()
}

func (s *POP3Session) command(format string, args ...any) (string, error) {
	if s.closed {
		return "", errors.New("POP3 session is closed")
	}
	if err := s.conn.SetDeadline(time.Now().Add(pop3CommandTimeout)); err != nil {
		return "", err
	}
	if _, err := fmt.Fprintf(s.conn, format+"\r\n", args...); err != nil {
		return "", err
	}
	return s.readStatus()
}

func (s *POP3Session) readStatus() (string, error) {
	line, err := s.readLine()
	if err != nil {
		return "", err
	}
	if line != "+OK" && !strings.HasPrefix(line, "+OK ") {
		return "", &pop3StatusError{line: line}
	}
	return line, nil
}

func (s *POP3Session) readLine() (string, error) {
	line, err := s.reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	if len(line) > maxPOP3LineLength {
		return "", errors.New("POP3 response line is too long")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (s *POP3Session) readMultiline(limit int, timeout time.Duration) ([]byte, error) {
	if err := s.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	for {
		line, err := s.reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if buffer.Len()+len(line) > limit {
			return nil, errors.New("POP3 response exceeds the size limit")
		}
		if line == ".\r\n" || line == ".\n" || line == "." {
			break
		}
		// RFC 1939 byte-stuffing: a line that starts with '.' carries one
		// extra leading dot that is removed before delivery.
		if strings.HasPrefix(line, ".") {
			line = line[1:]
		}
		buffer.WriteString(line)
	}
	return buffer.Bytes(), nil
}

type pop3StatusError struct {
	line string
}

func (e *pop3StatusError) Error() string {
	if strings.TrimSpace(e.line) == "" {
		return "POP3 server rejected the command"
	}
	return "POP3 server rejected the command: " + e.line
}
