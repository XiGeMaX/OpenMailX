package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openmailx/openmailx/internal/mailclient"
)

func TestCalDAVAndCardDAVMirrorSynchronization(t *testing.T) {
	app := newTestService(t, false)
	account := createTestAccount(t, app, app.UserPrincipal(), "imap", "iCloud Mirror", "mirror@icloud.test", "")
	now := formatTime(testEpoch)
	_, err := app.store.DB().ExecContext(t.Context(), `UPDATE accounts SET capabilities = ? WHERE id = ?`,
		encodeJSON([]string{"mail", "calendar", "contacts"}), account.ID)
	requireNoError(t, err)
	_, err = app.store.DB().ExecContext(t.Context(), `INSERT INTO account_connections(
		account_id, imap_host, imap_port, imap_security, imap_username,
		smtp_host, smtp_port, smtp_security, smtp_username, created_at, updated_at
	) VALUES (?, 'imap.mail.me.com', 993, 'tls', 'mirror@icloud.test',
		'smtp.mail.me.com', 587, 'starttls', 'mirror@icloud.test', ?, ?)`,
		account.ID, now, now)
	requireNoError(t, err)

	const calendarICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:dav-event-1\r\nSUMMARY:CalDAV planning\r\nLOCATION:Studio\r\nDESCRIPTION:Agenda\r\nDTSTART:20261218T090000Z\r\nDTEND:20261218T100000Z\r\nATTENDEE:mailto:maya@example.test\r\nEND:VEVENT\r\nEND:VCALENDAR"
	const vcard = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:dav-contact-1\r\nFN:Maya Lin\r\nEMAIL:maya@example.test\r\nTEL:+1 555 0100\r\nORG:Aster Studio\r\nEND:VCARD"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "mirror@icloud.test" || password != "app-password" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != "PROPFIND" && r.Method != "REPORT" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		switch r.URL.Path {
		case "/.well-known/caldav":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/.well-known/caldav</d:href><d:propstat><d:prop><d:current-user-principal><d:href>/principals/calendar/</d:href></d:current-user-principal></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/principals/calendar/":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:response><d:href>/principals/calendar/</d:href><d:propstat><d:prop><c:calendar-home-set><d:href>/calendars/user/</d:href></c:calendar-home-set></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/calendars/user/":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:response><d:href>/calendars/user/work/</d:href><d:propstat><d:prop><d:displayname>Work</d:displayname><d:resourcetype><d:collection/><c:calendar/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/calendars/user/work/":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:response><d:href>/calendars/user/work/event.ics</d:href><d:propstat><d:prop><c:calendar-data>` + calendarICS + `</c:calendar-data></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/.well-known/carddav":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/.well-known/carddav</d:href><d:propstat><d:prop><d:current-user-principal><d:href>/principals/contacts/</d:href></d:current-user-principal></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/principals/contacts/":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><d:response><d:href>/principals/contacts/</d:href><d:propstat><d:prop><a:addressbook-home-set><d:href>/addressbooks/user/</d:href></a:addressbook-home-set></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/addressbooks/user/":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><d:response><d:href>/addressbooks/user/people/</d:href><d:propstat><d:prop><d:displayname>People</d:displayname><d:resourcetype><d:collection/><a:addressbook/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		case "/addressbooks/user/people/":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><d:response><d:href>/addressbooks/user/people/maya.vcf</d:href><d:propstat><d:prop><a:address-data>` + vcard + `</a:address-data></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	app.externalURLs.calDAV = upstream.URL
	app.externalURLs.cardDAV = upstream.URL
	credentials := mailclient.Credentials{
		IMAPUsername: "mirror@icloud.test", IMAPPassword: "app-password",
	}

	requireNoError(t, app.syncExternalData(t.Context(), account.ID, credentials))
	events, err := app.ListEvents(t.Context(), app.UserPrincipal(), account.ID)
	requireNoError(t, err)
	if len(events) != 1 || events[0].Title != "CalDAV planning" ||
		events[0].Location != "Studio" || len(events[0].Attendees) != 1 ||
		!strings.EqualFold(events[0].Attendees[0], "maya@example.test") {
		t.Fatalf("CalDAV event mirror = %+v", events)
	}
	contacts, err := app.ListContacts(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(contacts) != 1 || contacts[0].Name != "Maya Lin" ||
		contacts[0].Email != "maya@example.test" || contacts[0].Phone != "+1 555 0100" ||
		contacts[0].Company != "Aster Studio" {
		t.Fatalf("CardDAV contact mirror = %+v", contacts)
	}
}

func TestIMAPSyncCapabilitiesAreLimitedToKnownDAVProviders(t *testing.T) {
	yes, no := true, false
	capabilities, err := imapCapabilities("imap.fastmail.com", nil, &yes, &no)
	requireNoError(t, err)
	if !containsString(capabilities, "calendar") || containsString(capabilities, "contacts") {
		t.Fatalf("Fastmail capabilities = %v", capabilities)
	}
	if _, err := imapCapabilities("imap.example.test", nil, &yes, nil); err == nil {
		t.Fatal("unknown IMAP host accepted calendar synchronization")
	}
}
