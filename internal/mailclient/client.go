package mailclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap"
	imapclient "github.com/emersion/go-imap/client"
	"github.com/emersion/go-sasl"
	"github.com/openmailx/openmailx/internal/buildinfo"
	xproxy "golang.org/x/net/proxy"
)

const (
	SecurityTLS      = "tls"
	SecuritySTARTTLS = "starttls"

	maxRawMessageSize = 32 << 20
	fetchBatchSize    = 40
)

var ErrMoveUnsupported = errors.New("mail server does not support moving messages")

type MoveResult struct {
	UIDValidity uint32
	UID         uint32
}

type Endpoint struct {
	Host     string
	Port     int
	Security string
}

type Config struct {
	IMAP Endpoint
	POP3 Endpoint
	SMTP Endpoint
}

type Credentials struct {
	IMAPUsername string            `json:"imapUsername"`
	IMAPPassword string            `json:"imapPassword"`
	POP3Username string            `json:"pop3Username,omitempty"`
	POP3Password string            `json:"pop3Password,omitempty"`
	SMTPUsername string            `json:"smtpUsername"`
	SMTPPassword string            `json:"smtpPassword"`
	Proxy        *ProxyConfig      `json:"proxy,omitempty"`
	OAuth        *OAuthCredentials `json:"oauth,omitempty"`
}

type ProxyConfig struct {
	Type     string `json:"type"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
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
	var messages []RemoteMessage
	snapshot, err := b.FetchFolderBatches(
		ctx, endpoint, credentials, remoteName, cursor, since, limit,
		func(_ FolderSnapshot, batch []RemoteMessage) error {
			messages = append(messages, batch...)
			return nil
		},
	)
	if err != nil {
		return FolderSnapshot{}, err
	}
	snapshot.Messages = messages
	return snapshot, nil
}

// FetchFolderBatches keeps at most one IMAP fetch batch of message bodies in
// memory. The final snapshot describes the cursor but intentionally leaves
// Messages empty; callers assemble or consume messages through onBatch.
func (b *Backend) FetchFolderBatches(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
	cursor FolderCursor,
	since time.Time,
	limit int,
	onBatch func(FolderSnapshot, []RemoteMessage) error,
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
	if limit <= 0 || limit > 5000 {
		limit = 1000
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
		if incremental {
			// Incremental sync must advance through a backlog without skipping it.
			uids = uids[:limit]
		} else {
			// An initial or reset snapshot keeps the newest messages in the window.
			uids = uids[len(uids)-limit:]
		}
	}
	if len(uids) == 0 {
		return snapshot, nil
	}
	snapshot.LastUID = uids[len(uids)-1]
	if onBatch == nil {
		onBatch = func(FolderSnapshot, []RemoteMessage) error { return nil }
	}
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
		batch := make([]RemoteMessage, 0, len(messages))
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
			batch = append(batch, RemoteMessage{
				UID:          message.Uid,
				Flags:        append([]string(nil), message.Flags...),
				InternalDate: message.InternalDate,
				Size:         message.Size,
				Raw:          raw,
			})
		}
		if len(batch) > 0 {
			sort.Slice(batch, func(i, j int) bool {
				return batch[i].UID < batch[j].UID
			})
			if consumeErr := onBatch(snapshot, batch); consumeErr != nil {
				return FolderSnapshot{}, consumeErr
			}
		}
	}
	return snapshot, nil
}

// WaitForMail holds a read-only IMAP IDLE session on one folder. It returns
// true after observing an arrival, allowing the caller to run the normal
// incremental sync path. Servers without IDLE use go-imap's bounded polling
// fallback so notification latency still improves without pretending the
// extension exists.
func (b *Backend) WaitForMail(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
) (bool, error) {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return false, err
	}
	defer session.close()
	status, err := session.client.Select(remoteName, true)
	if err != nil {
		return false, fmt.Errorf("selecting IMAP folder for realtime sync: %w", err)
	}
	updates := make(chan imapclient.Update, 32)
	session.client.Updates = updates
	knownMessages := status.Messages
	knownUnseen := status.Unseen
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- session.client.Idle(stop, &imapclient.IdleOptions{
			LogoutTimeout: 20 * time.Minute,
			PollInterval:  45 * time.Second,
		})
	}()
	var stopOnce sync.Once
	stopIdle := func() error {
		stopOnce.Do(func() { close(stop) })
		return <-done
	}
	for {
		select {
		case <-ctx.Done():
			_ = stopIdle()
			return false, ctx.Err()
		case err := <-done:
			if err != nil {
				return false, fmt.Errorf("watching IMAP folder: %w", err)
			}
			return false, nil
		case update := <-updates:
			arrived := false
			switch value := update.(type) {
			case *imapclient.MailboxUpdate:
				if value.Mailbox == nil {
					continue
				}
				arrived = value.Mailbox.Messages > knownMessages || value.Mailbox.Unseen > knownUnseen
				if value.Mailbox.Messages >= knownMessages {
					knownMessages = value.Mailbox.Messages
				}
				if value.Mailbox.Unseen >= knownUnseen {
					knownUnseen = value.Mailbox.Unseen
				}
			case *imapclient.MessageUpdate:
				if value.Message != nil && value.Message.SeqNum > knownMessages {
					arrived = true
				}
			}
			if arrived {
				_ = stopIdle()
				return true, nil
			}
		}
	}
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
	messageID string,
) (MoveResult, error) {
	session, err := b.dialIMAP(ctx, endpoint, credentials)
	if err != nil {
		return MoveResult{}, err
	}
	defer session.close()
	status, err := session.client.Select(remoteName, false)
	if err != nil {
		return MoveResult{}, fmt.Errorf("selecting IMAP folder: %w", err)
	}
	if uidValidity != 0 && status.UidValidity != uidValidity {
		return MoveResult{}, errors.New("IMAP UIDVALIDITY changed")
	}
	supported, err := session.client.Support("MOVE")
	if err != nil {
		return MoveResult{}, fmt.Errorf("checking IMAP MOVE support: %w", err)
	}
	if !supported {
		return MoveResult{}, ErrMoveUnsupported
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)
	if err := session.client.UidMove(seqset, destination); err != nil {
		return MoveResult{}, fmt.Errorf("moving IMAP message: %w", err)
	}
	if messageID == "" {
		return MoveResult{}, nil
	}
	// MOVE changes the remote UID. Re-map it immediately so a follow-up restore
	// or permanent delete still has a valid server reference before the next sync.
	status, err = session.client.Select(destination, true)
	if err != nil {
		return MoveResult{}, nil
	}
	criteria := imap.NewSearchCriteria()
	criteria.Header.Set("Message-Id", messageID)
	uids, err := session.client.UidSearch(criteria)
	if err != nil || len(uids) == 0 {
		return MoveResult{}, nil
	}
	var movedUID uint32
	for _, candidate := range uids {
		if candidate > movedUID {
			movedUID = candidate
		}
	}
	return MoveResult{UIDValidity: status.UidValidity, UID: movedUID}, nil
}

func (b *Backend) Delete(
	ctx context.Context,
	endpoint Endpoint,
	credentials Credentials,
	remoteName string,
	uidValidity uint32,
	uid uint32,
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
	if err := session.client.UidStore(seqset, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil); err != nil {
		return fmt.Errorf("marking IMAP message deleted: %w", err)
	}
	if err := session.client.Expunge(nil); err != nil {
		return fmt.Errorf("expunging IMAP message: %w", err)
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
	conn, err := dialMailServer(ctx, endpoint, credentials.Proxy)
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
	conn, err := dialMailServer(ctx, endpoint, credentials.Proxy)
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

func dialMailServer(ctx context.Context, endpoint Endpoint, proxyConfig *ProxyConfig) (net.Conn, error) {
	target := net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port))
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if proxyConfig == nil || proxyConfig.Type == "" {
		return dialer.DialContext(ctx, "tcp", target)
	}
	proxyAddress := net.JoinHostPort(proxyConfig.Host, strconv.Itoa(proxyConfig.Port))
	switch proxyConfig.Type {
	case "socks5":
		var auth *xproxy.Auth
		if proxyConfig.Username != "" {
			auth = &xproxy.Auth{User: proxyConfig.Username, Password: proxyConfig.Password}
		}
		proxyDialer, err := xproxy.SOCKS5("tcp", proxyAddress, auth, dialer)
		if err != nil {
			return nil, fmt.Errorf("initializing SOCKS5 proxy: %w", err)
		}
		if contextDialer, ok := proxyDialer.(xproxy.ContextDialer); ok {
			return contextDialer.DialContext(ctx, "tcp", target)
		}
		return proxyDialer.Dial("tcp", target)
	case "http":
		return dialHTTPConnect(ctx, dialer, proxyAddress, target, proxyConfig)
	default:
		return nil, fmt.Errorf("unsupported proxy type %q", proxyConfig.Type)
	}
}

func dialHTTPConnect(ctx context.Context, dialer *net.Dialer, proxyAddress, target string, proxyConfig *ProxyConfig) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddress)
	if err != nil {
		return nil, fmt.Errorf("connecting to HTTP proxy: %w", err)
	}
	fail := func(err error) (net.Conn, error) {
		_ = conn.Close()
		return nil, err
	}
	deadline := time.Now().Add(15 * time.Second)
	if value, ok := ctx.Deadline(); ok && value.Before(deadline) {
		deadline = value
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return fail(fmt.Errorf("setting proxy handshake deadline: %w", err))
	}
	var request strings.Builder
	fmt.Fprintf(&request, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: OpenMailX/0.2\r\n", target, target)
	if proxyConfig.Username != "" {
		credentials := base64.StdEncoding.EncodeToString([]byte(proxyConfig.Username + ":" + proxyConfig.Password))
		fmt.Fprintf(&request, "Proxy-Authorization: Basic %s\r\n", credentials)
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return fail(fmt.Errorf("writing HTTP proxy CONNECT request: %w", err))
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: target}})
	if err != nil {
		return fail(fmt.Errorf("reading HTTP proxy CONNECT response: %w", err))
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("HTTP proxy rejected CONNECT with status %d", response.StatusCode))
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return fail(fmt.Errorf("clearing proxy handshake deadline: %w", err))
	}
	if buffered := reader.Buffered(); buffered > 0 {
		return &bufferedConn{Conn: conn, reader: reader}, nil
	}
	return conn, nil
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(buffer []byte) (int, error) {
	return c.reader.Read(buffer)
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
			imap.RawString(fmt.Sprintf(`("name" "OpenMailX" "version" "%s" "vendor" "OpenMailX")`, buildinfo.Version)),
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
