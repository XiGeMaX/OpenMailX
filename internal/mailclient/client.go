package mailclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap"
	imapclient "github.com/emersion/go-imap/client"
	"github.com/emersion/go-sasl"
)

const (
	SecurityTLS      = "tls"
	SecuritySTARTTLS = "starttls"

	maxRawMessageSize = 32 << 20
	fetchBatchSize    = 40
)

var ErrMoveUnsupported = errors.New("mail server does not support moving messages")

type Endpoint struct {
	Host     string
	Port     int
	Security string
}

type Config struct {
	IMAP Endpoint
	SMTP Endpoint
}

type Credentials struct {
	IMAPUsername string            `json:"imapUsername"`
	IMAPPassword string            `json:"imapPassword"`
	SMTPUsername string            `json:"smtpUsername"`
	SMTPPassword string            `json:"smtpPassword"`
	OAuth        *OAuthCredentials `json:"oauth,omitempty"`
}

type OAuthCredentials struct {
	Provider     string    `json:"provider"`
	Subject      string    `json:"subject"`
	Email        string    `json:"email"`
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

type xoauth2Client struct {
	username    string
	accessToken string
	challenged  bool
}

type smtpXOAuth2Client struct {
	username    string
	accessToken string
	challenged  bool
}

func newXOAuth2Client(username, accessToken string) sasl.Client {
	return &xoauth2Client{username: username, accessToken: accessToken}
}

func newSMTPXOAuth2Client(username, accessToken string) smtp.Auth {
	return &smtpXOAuth2Client{username: username, accessToken: accessToken}
}

func xoauth2InitialResponse(username, accessToken string) ([]byte, error) {
	if strings.TrimSpace(username) == "" || strings.TrimSpace(accessToken) == "" {
		return nil, errors.New("OAuth mailbox username or access token is missing")
	}
	return []byte("user=" + username + "\x01auth=Bearer " + accessToken + "\x01\x01"), nil
}

func (c *xoauth2Client) Start() (string, []byte, error) {
	response, err := xoauth2InitialResponse(c.username, c.accessToken)
	return "XOAUTH2", response, err
}

func (c *xoauth2Client) Next(challenge []byte) ([]byte, error) {
	if len(challenge) > 0 && !c.challenged {
		c.challenged = true
		return []byte{}, nil
	}
	return nil, sasl.ErrUnexpectedServerChallenge
}

func (c *smtpXOAuth2Client) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	response, err := xoauth2InitialResponse(c.username, c.accessToken)
	return "XOAUTH2", response, err
}

func (c *smtpXOAuth2Client) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if more && len(fromServer) > 0 && !c.challenged {
		c.challenged = true
		return []byte{}, nil
	}
	return nil, errors.New("SMTP server rejected XOAUTH2 authentication")
}

type Backend struct {
	TLSConfig func(serverName string) *tls.Config
}

func NewBackend() *Backend {
	return &Backend{}
}

func (b *Backend) tlsConfig(serverName string) *tls.Config {
	var config *tls.Config
	if b != nil && b.TLSConfig != nil {
		config = b.TLSConfig(serverName)
	}
	if config == nil {
		config = &tls.Config{}
	} else {
		config = config.Clone()
	}
	if config.ServerName == "" {
		config.ServerName = serverName
	}
	if config.MinVersion == 0 {
		config.MinVersion = tls.VersionTLS12
	}
	return config
}

type StageError struct {
	Stage string
	Err   error
}

func (e *StageError) Error() string {
	return e.Stage + ": " + e.Err.Error()
}

func (e *StageError) Unwrap() error {
	return e.Err
}

type RemoteFolder struct {
	Name      string
	Delimiter string
	Role      string
	Special   string
}

type FolderCursor struct {
	UIDValidity uint32
	LastUID     uint32
}

type RemoteMessage struct {
	UID          uint32
	Flags        []string
	InternalDate time.Time
	Size         uint32
	Raw          []byte
}

type FolderSnapshot struct {
	UIDValidity uint32
	LastUID     uint32
	Reset       bool
	Skipped     int
	Messages    []RemoteMessage
}

type SendResult struct {
	Accepted  bool
	Ambiguous bool
}

func (b *Backend) Verify(ctx context.Context, config Config, credentials Credentials) error {
	session, err := b.dialIMAP(ctx, config.IMAP, credentials)
	if err != nil {
		return &StageError{Stage: "imap", Err: err}
	}
	if err := session.logout(); err != nil {
		session.close()
		return &StageError{Stage: "imap", Err: err}
	}
	if _, err := b.listFolders(ctx, config.IMAP, credentials); err != nil {
		return &StageError{Stage: "imap", Err: err}
	}
	if err := b.verifySMTP(ctx, config.SMTP, credentials); err != nil {
		return &StageError{Stage: "smtp", Err: err}
	}
	return nil
}

func (b *Backend) ListFolders(ctx context.Context, endpoint Endpoint, credentials Credentials) ([]RemoteFolder, error) {
	return b.listFolders(ctx, endpoint, credentials)
}

func (b *Backend) listFolders(ctx context.Context, endpoint Endpoint, credentials Credentials) ([]RemoteFolder, error) {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return nil, err
	}
	defer session.close()
	updates := make(chan *imap.MailboxInfo, 32)
	errs := make(chan error, 1)
	go func() {
		errs <- session.client.List("", "*", updates)
	}()
	var folders []RemoteFolder
	for info := range updates {
		if info == nil || strings.TrimSpace(info.Name) == "" {
			continue
		}
		special := ""
		for _, attribute := range info.Attributes {
			if strings.HasPrefix(attribute, `\`) {
				special = attribute
				break
			}
		}
		folders = append(folders, RemoteFolder{
			Name:      info.Name,
			Delimiter: info.Delimiter,
			Role:      inferFolderRole(info.Name, special),
			Special:   special,
		})
	}
	if err := <-errs; err != nil {
		return nil, fmt.Errorf("listing IMAP folders: %w", err)
	}
	sort.SliceStable(folders, func(i, j int) bool {
		return folderPriority(folders[i].Role) < folderPriority(folders[j].Role)
	})
	return folders, nil
}

func (b *Backend) FetchFolder(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
	cursor FolderCursor,
	since time.Time,
	limit int,
) (FolderSnapshot, error) {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return FolderSnapshot{}, err
	}
	defer session.close()
	status, err := session.client.Select(remoteName, true)
	if err != nil {
		return FolderSnapshot{}, fmt.Errorf("selecting IMAP folder: %w", err)
	}
	snapshot := FolderSnapshot{
		UIDValidity: status.UidValidity,
		LastUID:     cursor.LastUID,
		Reset:       cursor.UIDValidity != 0 && cursor.UIDValidity != status.UidValidity,
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	criteria := imap.NewSearchCriteria()
	incremental := !snapshot.Reset && cursor.UIDValidity == status.UidValidity && cursor.LastUID > 0
	if incremental {
		criteria.Uid = new(imap.SeqSet)
		criteria.Uid.AddRange(cursor.LastUID+1, 0)
	} else {
		criteria.Since = since.UTC()
		snapshot.LastUID = 0
	}
	uids, err := session.client.UidSearch(criteria)
	if err != nil {
		return FolderSnapshot{}, fmt.Errorf("searching IMAP folder: %w", err)
	}
	if incremental {
		filtered := uids[:0]
		for _, uid := range uids {
			if uid > cursor.LastUID {
				filtered = append(filtered, uid)
			}
		}
		uids = filtered
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	if len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	if len(uids) == 0 {
		return snapshot, nil
	}
	snapshot.LastUID = uids[len(uids)-1]
	bodySection := &imap.BodySectionName{Peek: true}
	items := []imap.FetchItem{
		imap.FetchUid,
		imap.FetchFlags,
		imap.FetchInternalDate,
		imap.FetchRFC822Size,
		bodySection.FetchItem(),
	}
	for start := 0; start < len(uids); start += fetchBatchSize {
		end := min(start+fetchBatchSize, len(uids))
		seqset := new(imap.SeqSet)
		seqset.AddNum(uids[start:end]...)
		messages, fetchErr := session.fetch(seqset, items, bodySection)
		if fetchErr != nil {
			return FolderSnapshot{}, fetchErr
		}
		for _, message := range messages {
			body := message.GetBody(bodySection)
			if body == nil {
				snapshot.Skipped++
				continue
			}
			raw, readErr := io.ReadAll(io.LimitReader(body, maxRawMessageSize+1))
			if readErr != nil {
				return FolderSnapshot{}, fmt.Errorf("reading IMAP message: %w", readErr)
			}
			if len(raw) > maxRawMessageSize {
				snapshot.Skipped++
				continue
			}
			snapshot.Messages = append(snapshot.Messages, RemoteMessage{
				UID:          message.Uid,
				Flags:        append([]string(nil), message.Flags...),
				InternalDate: message.InternalDate,
				Size:         message.Size,
				Raw:          raw,
			})
		}
	}
	sort.Slice(snapshot.Messages, func(i, j int) bool {
		return snapshot.Messages[i].UID < snapshot.Messages[j].UID
	})
	return snapshot, nil
}

func (s *imapSession) fetch(seqset *imap.SeqSet, items []imap.FetchItem, section *imap.BodySectionName) ([]*imap.Message, error) {
	updates := make(chan *imap.Message, fetchBatchSize)
	errs := make(chan error, 1)
	go func() {
		errs <- s.client.UidFetch(seqset, items, updates)
	}()
	var messages []*imap.Message
	for message := range updates {
		if message != nil && message.GetBody(section) != nil {
			messages = append(messages, message)
		}
	}
	if err := <-errs; err != nil {
		return nil, fmt.Errorf("fetching IMAP messages: %w", err)
	}
	return messages, nil
}

func (b *Backend) SetFlag(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
	uidValidity uint32,
	uid uint32,
	flag string,
	enabled bool,
) error {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return err
	}
	defer session.close()
	status, err := session.client.Select(remoteName, false)
	if err != nil {
		return fmt.Errorf("selecting IMAP folder: %w", err)
	}
	if uidValidity != 0 && status.UidValidity != uidValidity {
		return errors.New("IMAP UIDVALIDITY changed")
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	var operation imap.FlagsOp = imap.AddFlags
	if !enabled {
		operation = imap.RemoveFlags
	}
	if err := session.client.UidStore(seqset, imap.FormatFlagsOp(operation, true), []interface{}{flag}, nil); err != nil {
		return fmt.Errorf("updating IMAP flags: %w", err)
	}
	return nil
}

func (b *Backend) Move(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
	uidValidity uint32,
	uid uint32,
	destination string,
) error {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return err
	}
	defer session.close()
	status, err := session.client.Select(remoteName, false)
	if err != nil {
		return fmt.Errorf("selecting IMAP folder: %w", err)
	}
	if uidValidity != 0 && status.UidValidity != uidValidity {
		return errors.New("IMAP UIDVALIDITY changed")
	}
	supported, err := session.client.Support("MOVE")
	if err != nil {
		return fmt.Errorf("checking IMAP MOVE support: %w", err)
	}
	if !supported {
		return ErrMoveUnsupported
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	if err := session.client.UidMove(seqset, destination); err != nil {
		return fmt.Errorf("moving IMAP message: %w", err)
	}
	return nil
}

func (b *Backend) Append(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
	message []byte,
	date time.Time,
) error {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return err
	}
	defer session.close()
	if err := session.client.Append(remoteName, []string{imap.SeenFlag}, date, bytes.NewReader(message)); err != nil {
		return fmt.Errorf("appending message to IMAP: %w", err)
	}
	return nil
}

func (b *Backend) Send(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	from string,
	recipients []string,
	message []byte,
) (SendResult, error) {
	client, conn, stop, err := b.dialSMTP(ctx, endpoint, credentials)
	if err != nil {
		return SendResult{}, err
	}
	defer func() {
		stop()
		_ = conn.Close()
	}()
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return SendResult{}, fmt.Errorf("setting SMTP deadline: %w", err)
	}
	if err := client.Mail(from); err != nil {
		return SendResult{}, fmt.Errorf("SMTP sender rejected: %w", err)
	}
	for _, recipient := range recipients {
		if err := client.Rcpt(recipient); err != nil {
			return SendResult{}, fmt.Errorf("SMTP recipient rejected: %w", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return SendResult{}, fmt.Errorf("starting SMTP data: %w", err)
	}
	if _, err := writer.Write(message); err != nil {
		_ = writer.Close()
		return SendResult{Ambiguous: true}, fmt.Errorf("writing SMTP data: %w", err)
	}
	if err := writer.Close(); err != nil {
		var replyErr *textproto.Error
		if errors.As(err, &replyErr) {
			return SendResult{}, fmt.Errorf("SMTP data rejected: %w", err)
		}
		return SendResult{Ambiguous: true}, fmt.Errorf("committing SMTP data: %w", err)
	}
	_ = client.Quit()
	return SendResult{Accepted: true}, nil
}

func (b *Backend) verifySMTP(ctx context.Context, endpoint Endpoint, credentials Credentials) error {
	client, conn, stop, err := b.dialSMTP(ctx, endpoint, credentials)
	if err != nil {
		return err
	}
	defer func() {
		stop()
		_ = conn.Close()
	}()
	_ = client.Quit()
	return nil
}

func (b *Backend) dialSMTP(ctx context.Context, endpoint Endpoint, credentials Credentials) (*smtp.Client, net.Conn, func(), error) {
	conn, err := (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port)))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("connecting to SMTP server: %w", err)
	}
	stop := watchConnection(ctx, conn)
	closeWithError := func(err error) (*smtp.Client, net.Conn, func(), error) {
		stop()
		_ = conn.Close()
		return nil, nil, nil, err
	}
	if endpoint.Security == SecurityTLS {
		tlsConn := tls.Client(conn, b.tlsConfig(endpoint.Host))
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return closeWithError(fmt.Errorf("negotiating SMTP TLS: %w", err))
		}
		conn = tlsConn
	}
	client, err := smtp.NewClient(conn, endpoint.Host)
	if err != nil {
		return closeWithError(fmt.Errorf("initializing SMTP session: %w", err))
	}
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return closeWithError(fmt.Errorf("setting SMTP deadline: %w", err))
	}
	if endpoint.Security == SecuritySTARTTLS {
		supported, _ := client.Extension("STARTTLS")
		if !supported {
			return closeWithError(errors.New("SMTP server does not support STARTTLS"))
		}
		if err := client.StartTLS(b.tlsConfig(endpoint.Host)); err != nil {
			return closeWithError(fmt.Errorf("negotiating SMTP STARTTLS: %w", err))
		}
	}
	var auth smtp.Auth
	if credentials.OAuth != nil {
		auth = newSMTPXOAuth2Client(credentials.SMTPUsername, credentials.OAuth.AccessToken)
	} else {
		auth = smtp.PlainAuth("", credentials.SMTPUsername, credentials.SMTPPassword, endpoint.Host)
	}
	if err := client.Auth(auth); err != nil {
		return closeWithError(fmt.Errorf("authenticating to SMTP server: %w", err))
	}
	return client, conn, stop, nil
}

type imapSession struct {
	client *imapclient.Client
	conn   net.Conn
	stop   func()
	once   sync.Once
}

func (b *Backend) dialIMAP(ctx context.Context, endpoint Endpoint, credentials Credentials) (*imapSession, error) {
	conn, err := (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port)))
	if err != nil {
		return nil, fmt.Errorf("connecting to IMAP server: %w", err)
	}
	stop := watchConnection(ctx, conn)
	closeWithError := func(err error) (*imapSession, error) {
		stop()
		_ = conn.Close()
		return nil, err
	}
	if endpoint.Security == SecurityTLS {
		tlsConn := tls.Client(conn, b.tlsConfig(endpoint.Host))
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return closeWithError(fmt.Errorf("negotiating IMAP TLS: %w", err))
		}
		conn = tlsConn
	}
	client, err := imapclient.New(conn)
	if err != nil {
		return closeWithError(fmt.Errorf("initializing IMAP session: %w", err))
	}
	client.Timeout = 25 * time.Second
	client.ErrorLog = discardLogger{}
	if endpoint.Security == SecuritySTARTTLS {
		supported, _ := client.SupportStartTLS()
		if !supported {
			return closeWithError(errors.New("IMAP server does not support STARTTLS"))
		}
		if err := client.StartTLS(b.tlsConfig(endpoint.Host)); err != nil {
			return closeWithError(fmt.Errorf("negotiating IMAP STARTTLS: %w", err))
		}
	}
	var authErr error
	if credentials.OAuth != nil {
		authErr = client.Authenticate(newXOAuth2Client(credentials.IMAPUsername, credentials.OAuth.AccessToken))
	} else {
		if err := identifyIMAPClient(client); err != nil {
			return closeWithError(fmt.Errorf("identifying IMAP client: %w", err))
		}
		authErr = client.Login(credentials.IMAPUsername, credentials.IMAPPassword)
	}
	if authErr != nil {
		return closeWithError(fmt.Errorf("authenticating to IMAP server: %w", authErr))
	}
	return &imapSession{client: client, conn: conn, stop: stop}, nil
}

func identifyIMAPClient(client *imapclient.Client) error {
	supported, err := client.Support("ID")
	if err != nil {
		return err
	}
	if !supported {
		return nil
	}
	status, err := client.Execute(imapClientIDCommand(), nil)
	if err != nil {
		return err
	}
	return status.Err()
}

func imapClientIDCommand() *imap.Command {
	return &imap.Command{
		Name: "ID",
		Arguments: []interface{}{
			imap.RawString(`("name" "OpenMailX" "version" "0.2.0" "vendor" "OpenMailX")`),
		},
	}
}

func (s *imapSession) logout() error {
	defer s.close()
	if err := s.client.Logout(); err != nil {
		return fmt.Errorf("closing IMAP session: %w", err)
	}
	return nil
}

func (s *imapSession) close() {
	s.once.Do(func() {
		if s.client != nil && s.client.State() != imap.LogoutState {
			_ = s.conn.SetDeadline(time.Now().Add(2 * time.Second))
			_ = s.client.Logout()
		}
		if s.stop != nil {
			s.stop()
		}
		_ = s.conn.Close()
	})
}

type discardLogger struct{}

func (discardLogger) Printf(string, ...interface{}) {}
func (discardLogger) Println(...interface{})        {}

func watchConnection(ctx context.Context, conn net.Conn) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stop:
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stop)
			<-done
		})
	}
}

func inferFolderRole(name, attribute string) string {
	attribute = strings.ToLower(strings.TrimSpace(attribute))
	switch attribute {
	case `\inbox`:
		return "inbox"
	case `\sent`:
		return "sent"
	case `\drafts`:
		return "drafts"
	case `\archive`, `\all`:
		return "archive"
	case `\junk`:
		return "junk"
	case `\trash`:
		return "trash"
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case lower == "inbox":
		return "inbox"
	case strings.Contains(lower, "sent") || strings.Contains(lower, "已发送") || strings.Contains(lower, "发件箱"):
		return "sent"
	case strings.Contains(lower, "draft") || strings.Contains(lower, "草稿"):
		return "drafts"
	case strings.Contains(lower, "archive") || strings.Contains(lower, "归档"):
		return "archive"
	case strings.Contains(lower, "junk") || strings.Contains(lower, "spam") || strings.Contains(lower, "垃圾"):
		return "junk"
	case strings.Contains(lower, "trash") || strings.Contains(lower, "deleted") || strings.Contains(lower, "废纸") || strings.Contains(lower, "已删除"):
		return "trash"
	default:
		return ""
	}
}

func folderPriority(role string) int {
	switch role {
	case "inbox":
		return 0
	case "sent":
		return 1
	case "drafts":
		return 2
	case "archive":
		return 3
	case "junk":
		return 4
	case "trash":
		return 5
	default:
		return 6
	}
}
