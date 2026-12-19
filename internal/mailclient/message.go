package mailclient

import (
	"bytes"
	"fmt"
	"io"
	stdsmtp "mime"
	netmail "net/mail"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"
	"golang.org/x/net/html"
)

const (
	maxBodySize          = 4 << 20
	maxAttachmentSize    = 20 << 20
	maxMessageAttachment = 25 << 20
)

type Address struct {
	Name    string
	Address string
}

type RawAttachment struct {
	Filename  string
	MimeType  string
	ContentID string
	Content   []byte
}

type ParsedMessage struct {
	MessageID   string
	References  []string
	InReplyTo   string
	Subject     string
	From        Address
	To          []Address
	Cc          []Address
	Date        time.Time
	Body        string
	HTML        string
	Attachments []RawAttachment
}

type OutgoingMessage struct {
	From        Address
	To          []Address
	Cc          []Address
	Subject     string
	Body        string
	HTML        string
	MessageID   string
	InReplyTo   string
	References  []string
	Date        time.Time
	Attachments []RawAttachment
}

func ParseMessage(raw []byte, fallbackDate time.Time) (ParsedMessage, error) {
	reader, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return ParsedMessage{}, fmt.Errorf("opening MIME message: %w", err)
	}
	header := reader.Header
	subject, err := header.Subject()
	if err != nil {
		subject = ""
	}
	messageID, err := header.MessageID()
	if err != nil {
		messageID = ""
	}
	references, err := header.MsgIDList("References")
	if err != nil {
		references = nil
	}
	inReplyTo, err := header.MsgIDList("In-Reply-To")
	if err != nil {
		inReplyTo = nil
	}
	from, _ := addressList(header, "From")
	to, _ := addressList(header, "To")
	cc, _ := addressList(header, "Cc")
	date, err := header.Date()
	if err != nil || date.IsZero() {
		date = fallbackDate
	}
	parsed := ParsedMessage{
		MessageID:  normalizeMessageID(messageID),
		References: normalizeMessageIDs(references),
		Subject:    subject,
		From:       firstAddress(from),
		To:         to,
		Cc:         cc,
		Date:       date,
	}
	if len(parsed.References) > 0 {
		parsed.InReplyTo = parsed.References[len(parsed.References)-1]
	}
	if len(inReplyTo) > 0 {
		parsed.InReplyTo = normalizeMessageID(inReplyTo[len(inReplyTo)-1])
	}

	var plain, markup strings.Builder
	attachmentBytes := 0
	for {
		part, nextErr := reader.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return ParsedMessage{}, fmt.Errorf("reading MIME part: %w", nextErr)
		}
		switch partHeader := part.Header.(type) {
		case *mail.InlineHeader:
			contentType, _, _ := partHeader.ContentType()
			contentType = strings.ToLower(contentType)
			if contentType != "text/plain" && contentType != "text/html" {
				continue
			}
			data, readErr := readLimited(part.Body, maxBodySize)
			if readErr != nil {
				return ParsedMessage{}, fmt.Errorf("reading message body: %w", readErr)
			}
			if contentType == "text/plain" && plain.Len() == 0 {
				_, _ = plain.Write(data)
			} else if contentType == "text/html" && markup.Len() == 0 {
				_, _ = markup.Write(data)
			}
		case *mail.AttachmentHeader:
			filename, filenameErr := partHeader.Filename()
			if filenameErr != nil || strings.TrimSpace(filename) == "" {
				filename = "attachment"
			}
			contentType, _, _ := partHeader.ContentType()
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			remaining := maxMessageAttachment - attachmentBytes
			if remaining <= 0 {
				continue
			}
			limit := min(remaining, maxAttachmentSize)
			data, readErr := readAttachment(part.Body, limit)
			if readErr != nil {
				return ParsedMessage{}, fmt.Errorf("reading attachment: %w", readErr)
			}
			if data == nil {
				continue
			}
			attachmentBytes += len(data)
			parsed.Attachments = append(parsed.Attachments, RawAttachment{
				Filename:  SafeFilename(filename),
				MimeType:  contentType,
				ContentID: strings.Trim(partHeader.Header.Get("Content-ID"), "<> \t\r\n"),
				Content:   data,
			})
		}
	}
	if markup.Len() > 0 {
		parsed.HTML = markup.String()
	}
	if plain.Len() > 0 {
		parsed.Body = normalizeBody(plain.String())
	} else if markup.Len() > 0 {
		_, parsed.Body = SanitizeRichText(markup.String())
	}
	return parsed, nil
}

func BuildMessage(outgoing OutgoingMessage) ([]byte, error) {
	var output bytes.Buffer
	header := mail.HeaderFromMap(make(map[string][]string))
	header.SetDate(outgoing.Date)
	header.SetSubject(outgoing.Subject)
	header.SetAddressList("From", []*netmail.Address{{Name: outgoing.From.Name, Address: outgoing.From.Address}})
	header.SetAddressList("To", wireAddresses(outgoing.To))
	if len(outgoing.Cc) > 0 {
		header.SetAddressList("Cc", wireAddresses(outgoing.Cc))
	}
	header.SetMessageID(outgoing.MessageID)
	if outgoing.InReplyTo != "" {
		header.SetMsgIDList("In-Reply-To", []string{outgoing.InReplyTo})
	}
	if len(outgoing.References) > 0 {
		header.SetMsgIDList("References", outgoing.References)
	}
	writer, err := mail.CreateWriter(&output, header)
	if err != nil {
		return nil, fmt.Errorf("creating MIME message: %w", err)
	}
	inline, err := writer.CreateInline()
	if err != nil {
		return nil, fmt.Errorf("creating message body: %w", err)
	}
	for _, part := range []struct {
		contentType string
		content     string
	}{
		{"text/plain", outgoing.Body},
		{"text/html", SanitizeHTML(outgoing.HTML)},
	} {
		if part.contentType == "text/html" && part.content == "" {
			continue
		}
		inlineHeader := mail.InlineHeader{Header: message.HeaderFromMap(make(map[string][]string))}
		inlineHeader.SetContentType(part.contentType, map[string]string{"charset": "utf-8"})
		body, createErr := inline.CreatePart(inlineHeader)
		if createErr != nil {
			return nil, fmt.Errorf("creating %s part: %w", part.contentType, createErr)
		}
		if _, writeErr := io.WriteString(body, part.content); writeErr != nil {
			_ = body.Close()
			return nil, fmt.Errorf("writing %s body: %w", part.contentType, writeErr)
		}
		if closeErr := body.Close(); closeErr != nil {
			return nil, fmt.Errorf("closing %s body: %w", part.contentType, closeErr)
		}
	}
	if err := inline.Close(); err != nil {
		return nil, fmt.Errorf("closing inline message body: %w", err)
	}
	for _, attachment := range outgoing.Attachments {
		partHeader := mail.AttachmentHeader{Header: message.HeaderFromMap(make(map[string][]string))}
		filename := SafeFilename(attachment.Filename)
		mimeType := strings.TrimSpace(attachment.MimeType)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		partHeader.SetContentType(mimeType, map[string]string{"name": filename})
		partHeader.SetContentDisposition("attachment", map[string]string{"filename": filename})
		part, createErr := writer.CreateAttachment(partHeader)
		if createErr != nil {
			return nil, fmt.Errorf("creating attachment part: %w", createErr)
		}
		if _, writeErr := part.Write(attachment.Content); writeErr != nil {
			_ = part.Close()
			return nil, fmt.Errorf("writing attachment part: %w", writeErr)
		}
		if closeErr := part.Close(); closeErr != nil {
			return nil, fmt.Errorf("closing attachment part: %w", closeErr)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("closing MIME message: %w", err)
	}
	return output.Bytes(), nil
}

func addressList(header mail.Header, key string) ([]Address, error) {
	addresses, err := header.AddressList(key)
	if err != nil {
		return nil, err
	}
	result := make([]Address, 0, len(addresses))
	for _, address := range addresses {
		if address == nil || strings.TrimSpace(address.Address) == "" {
			continue
		}
		result = append(result, Address{Name: address.Name, Address: address.Address})
	}
	return result, nil
}

func firstAddress(addresses []Address) Address {
	if len(addresses) == 0 {
		return Address{}
	}
	return addresses[0]
}

func wireAddresses(addresses []Address) []*netmail.Address {
	result := make([]*netmail.Address, 0, len(addresses))
	for _, address := range addresses {
		result = append(result, &netmail.Address{Name: address.Name, Address: address.Address})
	}
	return result
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return data[:limit], nil
	}
	return data, nil
}

func readAttachment(reader io.Reader, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, nil
	}
	return data, nil
}

func SafeFilename(value string) string {
	value = strings.ReplaceAll(value, "\\", "/")
	value = path.Base(strings.TrimSpace(value))
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == 0 {
			return -1
		}
		return r
	}, value)
	value = strings.Trim(value, ". ")
	if value == "" || value == "." || value == ".." {
		value = "attachment"
	}
	if len(value) > 240 {
		value = value[:240]
		for !utf8.ValidString(value) && len(value) > 0 {
			value = value[:len(value)-1]
		}
	}
	return value
}

func normalizeMessageID(value string) string {
	return strings.Trim(strings.TrimSpace(value), "<>")
}

func normalizeMessageIDs(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = normalizeMessageID(value)
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}

func normalizeBody(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	for index := range lines {
		lines[index] = strings.TrimRightFunc(lines[index], unicode.IsSpace)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func htmlToText(markup string) string {
	tokenizer := html.NewTokenizer(strings.NewReader(markup))
	var output strings.Builder
	for {
		tokenType := tokenizer.Next()
		switch tokenType {
		case html.ErrorToken:
			return output.String()
		case html.TextToken:
			_, _ = output.WriteString(html.UnescapeString(string(tokenizer.Text())))
		case html.StartTagToken, html.EndTagToken:
			name, _ := tokenizer.TagName()
			switch strings.ToLower(string(name)) {
			case "br", "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
				output.WriteByte('\n')
			}
		}
	}
}

func AttachmentExtensionLabel(contentType string) string {
	_, params, err := stdsmtp.ParseMediaType(contentType)
	if err == nil {
		if filename := params["name"]; filename != "" {
			if ext := path.Ext(filename); ext != "" {
				return strings.ToUpper(strings.TrimPrefix(ext, "."))
			}
		}
	}
	return "FILE"
}
