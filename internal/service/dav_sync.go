package service

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	ics "github.com/arran4/golang-ical"

	"github.com/openmailx/openmailx/internal/mailclient"
)

const maxDAVResponseBytes = 16 << 20

const davPropsPrincipal = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:current-user-principal/></d:prop></d:propfind>`

const davPropsHome = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:a="urn:ietf:params:xml:ns:carddav">
<d:prop><c:calendar-home-set/><a:addressbook-home-set/></d:prop></d:propfind>`

const davPropsCollections = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:displayname/><d:resourcetype/></d:prop></d:propfind>`

const davCalendarQuery = `<?xml version="1.0" encoding="utf-8"?>
<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav">
<d:prop><d:getetag/><c:calendar-data/></d:prop>
<c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT">
<c:time-range start="%s" end="%s"/>
</c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`

const davAddressQuery = `<?xml version="1.0" encoding="utf-8"?>
<a:addressbook-query xmlns:d="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav">
<d:prop><d:getetag/><a:address-data/></d:prop>
<a:filter/></a:addressbook-query>`

type davMultistatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href      string        `xml:"href"`
	Propstats []davPropstat `xml:"propstat"`
}

type davPropstat struct {
	Status string  `xml:"status"`
	Prop   davProp `xml:"prop"`
}

type davProp struct {
	CurrentUserPrincipal davHref         `xml:"current-user-principal"`
	CalendarHomeSet      davHref         `xml:"calendar-home-set"`
	AddressBookHomeSet   davHref         `xml:"addressbook-home-set"`
	DisplayName          string          `xml:"displayname"`
	ResourceType         davResourceType `xml:"resourcetype"`
	CalendarData         string          `xml:"calendar-data"`
	AddressData          string          `xml:"address-data"`
}

type davHref struct {
	Href string `xml:"href"`
}

type davResourceType struct {
	Collection  *struct{} `xml:"collection"`
	Calendar    *struct{} `xml:"calendar"`
	AddressBook *struct{} `xml:"addressbook"`
}

type davCollection struct {
	URL  string
	Name string
}

func imapSupportsDAV(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return host == "imap.mail.me.com" ||
		host == "imap.fastmail.com" ||
		strings.HasSuffix(host, ".fastmail.com")
}

func (s *Service) fetchDAVCalendars(
	ctx context.Context,
	accountID string,
	credentials mailclient.Credentials,
) ([]remoteCalendar, error) {
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return nil, err
	}
	base := s.externalURLs.calDAV
	if base == "" {
		switch strings.ToLower(connection.IMAPHost) {
		case "imap.mail.me.com":
			base = "https://caldav.icloud.com"
		case "imap.fastmail.com", "caldav.fastmail.com":
			base = "https://caldav.fastmail.com"
		default:
			return nil, errors.New("this IMAP provider does not advertise calendar synchronization")
		}
	}
	collections, err := s.discoverDAVCollections(ctx, base, credentials, "calendar")
	if err != nil {
		return nil, fmt.Errorf("discovering calendars: %w", err)
	}
	now := s.clock()
	query := fmt.Sprintf(
		davCalendarQuery,
		now.Add(-30*24*time.Hour).UTC().Format("20060102T150405Z"),
		now.Add(365*24*time.Hour).UTC().Format("20060102T150405Z"),
	)
	calendars := make([]remoteCalendar, 0, len(collections))
	for index, collection := range collections {
		_, body, err := s.davRequest(ctx, collection.URL, credentials, "REPORT", "1", query, "CalDAV")
		if err != nil {
			return nil, err
		}
		response, err := decodeDAVMultistatus(body)
		if err != nil {
			return nil, fmt.Errorf("decoding CalDAV response: %w", err)
		}
		calendar := remoteCalendar{
			ID: collection.URL, Name: firstNonEmpty(collection.Name, "Calendar"),
			Color: "#2563d9", IsPrimary: index == 0,
		}
		for _, item := range response.Responses {
			data := mergedDAVProp(item).CalendarData
			if strings.TrimSpace(data) == "" {
				continue
			}
			calendar.Events = append(calendar.Events, parseRemoteICalEvents(data)...)
		}
		calendars = append(calendars, calendar)
	}
	return calendars, nil
}

func (s *Service) fetchDAVContacts(
	ctx context.Context,
	accountID string,
	credentials mailclient.Credentials,
) ([]remoteContact, error) {
	connection, err := s.accountConnection(ctx, accountID)
	if err != nil {
		return nil, err
	}
	base := s.externalURLs.cardDAV
	if base == "" {
		switch strings.ToLower(connection.IMAPHost) {
		case "imap.mail.me.com":
			base = "https://contacts.icloud.com"
		case "imap.fastmail.com", "carddav.fastmail.com":
			base = "https://carddav.fastmail.com"
		default:
			return nil, errors.New("this IMAP provider does not advertise contact synchronization")
		}
	}
	collections, err := s.discoverDAVCollections(ctx, base, credentials, "addressbook")
	if err != nil {
		return nil, fmt.Errorf("discovering address books: %w", err)
	}
	var contacts []remoteContact
	for _, collection := range collections {
		_, body, err := s.davRequest(ctx, collection.URL, credentials, "REPORT", "1", davAddressQuery, "CardDAV")
		if err != nil {
			return nil, err
		}
		response, err := decodeDAVMultistatus(body)
		if err != nil {
			return nil, fmt.Errorf("decoding CardDAV response: %w", err)
		}
		for _, item := range response.Responses {
			data := mergedDAVProp(item).AddressData
			contact, ok := parseRemoteVCard(data, item.Href)
			if ok {
				contacts = append(contacts, contact)
			}
		}
	}
	return contacts, nil
}

func (s *Service) discoverDAVCollections(
	ctx context.Context,
	base string,
	credentials mailclient.Credentials,
	resourceType string,
) ([]davCollection, error) {
	wellKnown := strings.TrimRight(base, "/") + "/.well-known/" + map[bool]string{true: "caldav", false: "carddav"}[resourceType == "calendar"]
	_, body, err := s.davRequest(ctx, wellKnown, credentials, "PROPFIND", "0", davPropsPrincipal, "WebDAV")
	if err != nil {
		return nil, err
	}
	principalResponse, err := decodeDAVMultistatus(body)
	if err != nil {
		return nil, err
	}
	principal := ""
	if len(principalResponse.Responses) > 0 {
		principal = mergedDAVProp(principalResponse.Responses[0]).CurrentUserPrincipal.Href
	}
	if strings.TrimSpace(principal) == "" {
		return nil, errors.New("server did not return a current-user principal")
	}
	principalURL, err := trustedDAVHref(wellKnown, principal, base)
	if err != nil {
		return nil, err
	}
	_, body, err = s.davRequest(ctx, principalURL, credentials, "PROPFIND", "0", davPropsHome, "WebDAV")
	if err != nil {
		return nil, err
	}
	homeResponse, err := decodeDAVMultistatus(body)
	if err != nil {
		return nil, err
	}
	home := ""
	if len(homeResponse.Responses) > 0 {
		prop := mergedDAVProp(homeResponse.Responses[0])
		if resourceType == "calendar" {
			home = prop.CalendarHomeSet.Href
		} else {
			home = prop.AddressBookHomeSet.Href
		}
	}
	if strings.TrimSpace(home) == "" {
		return nil, errors.New("server did not return a collection home")
	}
	homeURL, err := trustedDAVHref(principalURL, home, base)
	if err != nil {
		return nil, err
	}
	_, body, err = s.davRequest(ctx, homeURL, credentials, "PROPFIND", "1", davPropsCollections, "WebDAV")
	if err != nil {
		return nil, err
	}
	collectionsResponse, err := decodeDAVMultistatus(body)
	if err != nil {
		return nil, err
	}
	var collections []davCollection
	seen := make(map[string]struct{})
	for _, item := range collectionsResponse.Responses {
		prop := mergedDAVProp(item)
		supported := prop.ResourceType.Calendar != nil
		if resourceType == "addressbook" {
			supported = prop.ResourceType.AddressBook != nil
		}
		if !supported {
			continue
		}
		collectionURL, err := trustedDAVHref(homeURL, item.Href, base)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[collectionURL]; exists {
			continue
		}
		seen[collectionURL] = struct{}{}
		collections = append(collections, davCollection{URL: collectionURL, Name: strings.TrimSpace(prop.DisplayName)})
	}
	if len(collections) == 0 {
		return nil, fmt.Errorf("no %s collections were found", resourceType)
	}
	return collections, nil
}

func (s *Service) davRequest(
	ctx context.Context,
	endpoint string,
	credentials mailclient.Credentials,
	method,
	depth,
	xmlBody,
	resource string,
) (string, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(xmlBody))
	if err != nil {
		return "", nil, err
	}
	if credentials.IMAPUsername != "" && credentials.IMAPPassword != "" {
		request.SetBasicAuth(credentials.IMAPUsername, credentials.IMAPPassword)
	}
	request.Header.Set("Accept", "application/xml, text/xml")
	request.Header.Set("Content-Type", "application/xml; charset=utf-8")
	request.Header.Set("Depth", depth)
	response, err := s.externalHTTP.Do(request)
	if err != nil {
		return "", nil, fmt.Errorf("%s request failed: %w", resource, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusMultiStatus && response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return "", nil, &externalSyncError{resource: resource, status: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxDAVResponseBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("reading %s response: %w", resource, err)
	}
	if len(body) > maxDAVResponseBytes {
		return "", nil, fmt.Errorf("%s response is too large", resource)
	}
	finalURL := endpoint
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL.String()
	}
	return finalURL, body, nil
}

func decodeDAVMultistatus(body []byte) (davMultistatus, error) {
	var response davMultistatus
	if err := xml.Unmarshal(body, &response); err != nil {
		return response, err
	}
	if len(response.Responses) == 0 {
		return response, errors.New("WebDAV response did not contain resources")
	}
	return response, nil
}

func mergedDAVProp(response davResponse) davProp {
	var merged davProp
	for _, propstat := range response.Propstats {
		prop := propstat.Prop
		if merged.CurrentUserPrincipal.Href == "" {
			merged.CurrentUserPrincipal = prop.CurrentUserPrincipal
		}
		if merged.CalendarHomeSet.Href == "" {
			merged.CalendarHomeSet = prop.CalendarHomeSet
		}
		if merged.AddressBookHomeSet.Href == "" {
			merged.AddressBookHomeSet = prop.AddressBookHomeSet
		}
		if merged.DisplayName == "" {
			merged.DisplayName = prop.DisplayName
		}
		if merged.ResourceType.Calendar == nil {
			merged.ResourceType.Calendar = prop.ResourceType.Calendar
		}
		if merged.ResourceType.AddressBook == nil {
			merged.ResourceType.AddressBook = prop.ResourceType.AddressBook
		}
		if merged.CalendarData == "" {
			merged.CalendarData = prop.CalendarData
		}
		if merged.AddressData == "" {
			merged.AddressData = prop.AddressData
		}
	}
	return merged
}

func trustedDAVHref(previous, candidate, base string) (string, error) {
	previousURL, previousErr := url.Parse(previous)
	baseURL, baseErr := url.Parse(base)
	if previousErr != nil || baseErr != nil {
		return "", errors.New("DAV base URL is invalid")
	}
	reference, err := url.Parse(strings.TrimSpace(candidate))
	if err != nil {
		return "", errors.New("DAV server returned an invalid URL")
	}
	resolved := previousURL.ResolveReference(reference)
	rootHost := strings.ToLower(baseURL.Hostname())
	nextHost := strings.ToLower(resolved.Hostname())
	if resolved.Scheme != baseURL.Scheme || !sameDAVDomain(rootHost, nextHost) {
		return "", errors.New("DAV server returned an untrusted collection URL")
	}
	return resolved.String(), nil
}

func sameDAVDomain(root, candidate string) bool {
	if root == candidate {
		return true
	}
	rootParts := strings.Split(root, ".")
	if len(rootParts) < 2 {
		return false
	}
	domain := strings.Join(rootParts[len(rootParts)-2:], ".")
	return candidate == domain || strings.HasSuffix(candidate, "."+domain)
}

func parseRemoteICalEvents(data string) []remoteCalendarEvent {
	calendar, err := ics.ParseCalendar(strings.NewReader(data))
	if err != nil {
		return nil
	}
	var result []remoteCalendarEvent
	for _, event := range calendar.Events() {
		if strings.EqualFold(davPropertyValue(event.GetProperty(ics.ComponentPropertyStatus)), "CANCELLED") {
			continue
		}
		start, err := event.GetStartAt()
		if err != nil {
			continue
		}
		end, err := event.GetEndAt()
		if err != nil || !end.After(start) {
			continue
		}
		id := strings.TrimSpace(event.Id())
		if id == "" {
			continue
		}
		allDay := len(strings.TrimSpace(davPropertyValue(event.GetProperty(ics.ComponentPropertyDtStart)))) == 8
		var attendees []string
		for _, property := range event.GetProperties(ics.ComponentPropertyAttendee) {
			value := strings.TrimSpace(property.Value)
			value = strings.TrimPrefix(strings.TrimPrefix(value, "MAILTO:"), "mailto:")
			if value != "" {
				attendees = append(attendees, value)
			}
		}
		result = append(result, remoteCalendarEvent{
			ID: id, Title: firstNonEmpty(davPropertyValue(event.GetProperty(ics.ComponentPropertySummary)), "Untitled event"),
			Location: davPropertyValue(event.GetProperty(ics.ComponentPropertyLocation)),
			StartsAt: start.UTC(), EndsAt: end.UTC(), AllDay: allDay, Attendees: attendees,
			Notes: davPropertyValue(event.GetProperty(ics.ComponentPropertyDescription)),
		})
	}
	return result
}

func davPropertyValue(property *ics.IANAProperty) string {
	if property == nil {
		return ""
	}
	return strings.TrimSpace(property.Value)
}

func parseRemoteVCard(data, fallbackID string) (remoteContact, bool) {
	unfolded := strings.NewReplacer("\r\n ", "", "\r\n\t", "", "\n ", "", "\n\t", "").Replace(data)
	var contact remoteContact
	contact.ID = fallbackID
	for _, line := range strings.Split(strings.ReplaceAll(unfolded, "\r\n", "\n"), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToUpper(strings.SplitN(key, ";", 2)[0])
		value = strings.TrimSpace(value)
		switch key {
		case "UID":
			if value != "" {
				contact.ID = value
			}
		case "FN":
			contact.Name = decodeVCardText(value)
		case "EMAIL":
			if contact.Email == "" {
				contact.Email = strings.TrimSpace(value)
			}
		case "TEL":
			if contact.Phone == "" {
				contact.Phone = strings.TrimSpace(value)
			}
		case "ORG":
			if contact.Company == "" {
				contact.Company = decodeVCardText(strings.SplitN(value, ";", 2)[0])
			}
		case "NOTE":
			contact.Notes = decodeVCardText(value)
		}
	}
	if contact.ID == "" || contact.Email == "" {
		return remoteContact{}, false
	}
	if contact.Name == "" {
		contact.Name = contact.Email
	}
	return contact, true
}

func decodeVCardText(value string) string {
	return strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`).Replace(strings.TrimSpace(value))
}
