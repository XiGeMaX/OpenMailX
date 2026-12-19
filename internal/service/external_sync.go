package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/mailclient"
	"github.com/openmailx/openmailx/internal/mailoauth"
	"github.com/openmailx/openmailx/internal/security"
)

const maxExternalResponseBytes = 8 << 20

type externalDataEndpoints struct {
	google         string
	microsoftGraph string
	calDAV         string
	cardDAV        string
}

func defaultExternalDataEndpoints() externalDataEndpoints {
	return externalDataEndpoints{
		google:         "https://www.googleapis.com",
		microsoftGraph: "https://graph.microsoft.com",
	}
}

type externalSyncError struct {
	resource string
	status   int
}

func (e *externalSyncError) Error() string {
	return fmt.Sprintf("%s synchronization returned HTTP %d", e.resource, e.status)
}

type remoteCalendar struct {
	ID        string
	Name      string
	Color     string
	IsPrimary bool
	Events    []remoteCalendarEvent
}

type remoteCalendarEvent struct {
	ID        string
	Title     string
	Location  string
	StartsAt  time.Time
	EndsAt    time.Time
	AllDay    bool
	Attendees []string
	Notes     string
}

type remoteContact struct {
	ID      string
	Name    string
	Email   string
	Phone   string
	Company string
	Notes   string
}

func (s *Service) syncExternalData(ctx context.Context, accountID string, credentials mailclient.Credentials) error {
	account, err := s.accountByID(ctx, accountID)
	if err != nil {
		return err
	}
	if !containsString(account.Capabilities, "calendar") && !containsString(account.Capabilities, "contacts") {
		return nil
	}
	provider := account.Provider
	token := ""
	if credentials.OAuth != nil {
		token = credentials.OAuth.AccessToken
		provider = credentials.OAuth.Provider
	}
	if provider != mailoauth.Gmail && provider != mailoauth.Microsoft && provider != "imap" {
		return errors.New("this mail provider does not support calendar or contact synchronization")
	}
	if containsString(account.Capabilities, "calendar") {
		if err := s.syncProviderCalendars(ctx, accountID, provider, token, credentials); err != nil {
			return fmt.Errorf("synchronizing calendar data: %w", err)
		}
	}
	if containsString(account.Capabilities, "contacts") {
		if err := s.syncProviderContacts(ctx, accountID, provider, token, credentials); err != nil {
			return fmt.Errorf("synchronizing contact data: %w", err)
		}
	}
	s.publishForAccount(ctx, accountID, "account.external-data.synced", map[string]string{"accountId": accountID})
	return nil
}

func (s *Service) syncProviderCalendars(
	ctx context.Context,
	accountID, provider, token string,
	credentials mailclient.Credentials,
) error {
	var calendars []remoteCalendar
	var err error
	switch provider {
	case mailoauth.Gmail:
		calendars, err = s.fetchGoogleCalendars(ctx, token)
	case mailoauth.Microsoft:
		calendars, err = s.fetchMicrosoftCalendars(ctx, token)
	case "imap":
		calendars, err = s.fetchDAVCalendars(ctx, accountID, credentials)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return s.storeRemoteCalendars(ctx, accountID, calendars)
}

func (s *Service) syncProviderContacts(
	ctx context.Context,
	accountID, provider, token string,
	credentials mailclient.Credentials,
) error {
	var contacts []remoteContact
	var err error
	switch provider {
	case mailoauth.Gmail:
		contacts, err = s.fetchGoogleContacts(ctx, token)
	case mailoauth.Microsoft:
		contacts, err = s.fetchMicrosoftContacts(ctx, token)
	case "imap":
		contacts, err = s.fetchDAVContacts(ctx, accountID, credentials)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return s.storeRemoteContacts(ctx, accountID, contacts)
}

func (s *Service) fetchGoogleCalendars(ctx context.Context, token string) ([]remoteCalendar, error) {
	query := url.Values{"minAccessRole": {"reader"}, "showHidden": {"true"}}
	next := s.externalURL(s.externalURLs.google, "/calendar/v3/users/me/calendarList", query)
	var calendars []remoteCalendar
	for next != "" {
		var page struct {
			Items []struct {
				ID              string `json:"id"`
				Summary         string `json:"summary"`
				BackgroundColor string `json:"backgroundColor"`
				Primary         bool   `json:"primary"`
				Deleted         bool   `json:"deleted"`
				Hidden          bool   `json:"hidden"`
			} `json:"items"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := s.getExternalJSON(ctx, next, token, "Google Calendar", &page); err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if item.Deleted || item.Hidden || strings.TrimSpace(item.ID) == "" {
				continue
			}
			calendar := remoteCalendar{
				ID: item.ID, Name: firstNonEmpty(strings.TrimSpace(item.Summary), "Calendar"),
				Color: validExternalColor(item.BackgroundColor), IsPrimary: item.Primary,
			}
			events, err := s.fetchGoogleCalendarEvents(ctx, token, item.ID)
			if err != nil {
				return nil, err
			}
			calendar.Events = events
			calendars = append(calendars, calendar)
		}
		next = ""
		if page.NextPageToken != "" {
			nextQuery := url.Values{"minAccessRole": {"reader"}, "showHidden": {"true"}, "pageToken": {page.NextPageToken}}
			next = s.externalURL(s.externalURLs.google, "/calendar/v3/users/me/calendarList", nextQuery)
		}
	}
	return calendars, nil
}

func (s *Service) fetchGoogleCalendarEvents(ctx context.Context, token, calendarID string) ([]remoteCalendarEvent, error) {
	now := s.clock()
	query := url.Values{
		"singleEvents": {"true"},
		"showDeleted":  {"true"},
		"maxResults":   {"2500"},
		"timeMin":      {now.Add(-30 * 24 * time.Hour).Format(time.RFC3339)},
		"timeMax":      {now.Add(365 * 24 * time.Hour).Format(time.RFC3339)},
		"orderBy":      {"startTime"},
	}
	next := s.externalURL(
		s.externalURLs.google,
		"/calendar/v3/calendars/"+url.PathEscape(calendarID)+"/events",
		query,
	)
	var result []remoteCalendarEvent
	for next != "" {
		var page struct {
			Items []struct {
				ID          string `json:"id"`
				Status      string `json:"status"`
				Summary     string `json:"summary"`
				Location    string `json:"location"`
				Description string `json:"description"`
				Start       struct {
					DateTime string `json:"dateTime"`
					Date     string `json:"date"`
				} `json:"start"`
				End struct {
					DateTime string `json:"dateTime"`
					Date     string `json:"date"`
				} `json:"end"`
				Attendees []struct {
					Email string `json:"email"`
					Name  string `json:"displayName"`
				} `json:"attendees"`
			} `json:"items"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := s.getExternalJSON(ctx, next, token, "Google Calendar", &page); err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if item.ID == "" || strings.EqualFold(item.Status, "cancelled") {
				continue
			}
			start, allDay, err := parseGoogleEventTime(item.Start.DateTime, item.Start.Date)
			if err != nil {
				continue
			}
			end, _, err := parseGoogleEventTime(item.End.DateTime, item.End.Date)
			if err != nil || !end.After(start) {
				continue
			}
			attendees := make([]string, 0, len(item.Attendees))
			for _, attendee := range item.Attendees {
				value := firstNonEmpty(strings.TrimSpace(attendee.Email), strings.TrimSpace(attendee.Name))
				if value != "" {
					attendees = append(attendees, value)
				}
			}
			result = append(result, remoteCalendarEvent{
				ID: item.ID, Title: firstNonEmpty(strings.TrimSpace(item.Summary), "Untitled event"),
				Location: item.Location, StartsAt: start, EndsAt: end, AllDay: allDay,
				Attendees: attendees, Notes: item.Description,
			})
		}
		next = ""
		if page.NextPageToken != "" {
			nextQuery := cloneValues(query)
			nextQuery.Set("pageToken", page.NextPageToken)
			next = s.externalURL(
				s.externalURLs.google,
				"/calendar/v3/calendars/"+url.PathEscape(calendarID)+"/events",
				nextQuery,
			)
		}
	}
	return result, nil
}

func (s *Service) fetchGoogleContacts(ctx context.Context, token string) ([]remoteContact, error) {
	query := url.Values{
		"personFields": {"names,emailAddresses,phoneNumbers,organizations,biographies"},
		"pageSize":     {"1000"},
	}
	next := s.externalURL(s.externalURLs.google, "/v1/people/me/connections", query)
	var result []remoteContact
	for next != "" {
		var page struct {
			Connections []struct {
				ResourceName   string           `json:"resourceName"`
				Names          []map[string]any `json:"names"`
				EmailAddresses []map[string]any `json:"emailAddresses"`
				PhoneNumbers   []map[string]any `json:"phoneNumbers"`
				Organizations  []map[string]any `json:"organizations"`
				Biographies    []map[string]any `json:"biographies"`
			} `json:"connections"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := s.getExternalJSON(ctx, next, token, "Google Contacts", &page); err != nil {
			return nil, err
		}
		for _, item := range page.Connections {
			email := firstExternalMapValue(item.EmailAddresses, "value")
			if item.ResourceName == "" || email == "" {
				continue
			}
			result = append(result, remoteContact{
				ID: item.ResourceName, Name: firstNonEmpty(firstExternalMapValue(item.Names, "displayName"), email),
				Email: email, Phone: firstExternalMapValue(item.PhoneNumbers, "value"),
				Company: firstExternalMapValue(item.Organizations, "name"),
				Notes:   firstExternalMapValue(item.Biographies, "value"),
			})
		}
		next = ""
		if page.NextPageToken != "" {
			nextQuery := cloneValues(query)
			nextQuery.Set("pageToken", page.NextPageToken)
			next = s.externalURL(s.externalURLs.google, "/v1/people/me/connections", nextQuery)
		}
	}
	return result, nil
}

func (s *Service) fetchMicrosoftCalendars(ctx context.Context, token string) ([]remoteCalendar, error) {
	query := url.Values{"$select": {"id,name,color,hexColor,isDefaultCalendar"}}
	next := s.externalURL(s.externalURLs.microsoftGraph, "/v1.0/me/calendars", query)
	var result []remoteCalendar
	for next != "" {
		var page struct {
			Value []struct {
				ID                string `json:"id"`
				Name              string `json:"name"`
				HexColor          string `json:"hexColor"`
				IsDefaultCalendar bool   `json:"isDefaultCalendar"`
			} `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := s.getExternalJSON(ctx, next, token, "Microsoft Calendar", &page); err != nil {
			return nil, err
		}
		for _, item := range page.Value {
			if strings.TrimSpace(item.ID) == "" {
				continue
			}
			calendar := remoteCalendar{
				ID: item.ID, Name: firstNonEmpty(strings.TrimSpace(item.Name), "Calendar"),
				Color: validExternalColor(item.HexColor), IsPrimary: item.IsDefaultCalendar,
			}
			events, err := s.fetchMicrosoftCalendarEvents(ctx, token, item.ID)
			if err != nil {
				return nil, err
			}
			calendar.Events = events
			result = append(result, calendar)
		}
		next = ""
		if page.NextLink != "" {
			checked, err := trustedExternalNextLink(next, page.NextLink, s.externalURLs.microsoftGraph)
			if err != nil {
				return nil, err
			}
			next = checked
		}
	}
	return result, nil
}

func (s *Service) fetchMicrosoftCalendarEvents(ctx context.Context, token, calendarID string) ([]remoteCalendarEvent, error) {
	now := s.clock()
	query := url.Values{
		"startDateTime": {now.Add(-30 * 24 * time.Hour).Format(time.RFC3339)},
		"endDateTime":   {now.Add(365 * 24 * time.Hour).Format(time.RFC3339)},
		"$top":          {"250"},
		"$select":       {"id,subject,location,bodyPreview,start,end,isAllDay,attendees,isCancelled"},
	}
	next := s.externalURL(
		s.externalURLs.microsoftGraph,
		"/v1.0/me/calendars/"+url.PathEscape(calendarID)+"/calendarView",
		query,
	)
	var result []remoteCalendarEvent
	for next != "" {
		var page struct {
			Value []struct {
				ID       string `json:"id"`
				Subject  string `json:"subject"`
				Location struct {
					DisplayName string `json:"displayName"`
				} `json:"location"`
				BodyPreview string `json:"bodyPreview"`
				Start       struct {
					DateTime string `json:"dateTime"`
				} `json:"start"`
				End struct {
					DateTime string `json:"dateTime"`
				} `json:"end"`
				IsAllDay    bool `json:"isAllDay"`
				IsCancelled bool `json:"isCancelled"`
				Attendees   []struct {
					EmailAddress struct {
						Address string `json:"address"`
						Name    string `json:"name"`
					} `json:"emailAddress"`
				} `json:"attendees"`
			} `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := s.getExternalJSON(ctx, next, token, "Microsoft Calendar", &page); err != nil {
			return nil, err
		}
		for _, item := range page.Value {
			if item.ID == "" || item.IsCancelled {
				continue
			}
			start, err := parseMicrosoftTime(item.Start.DateTime)
			if err != nil {
				continue
			}
			end, err := parseMicrosoftTime(item.End.DateTime)
			if err != nil || !end.After(start) {
				continue
			}
			attendees := make([]string, 0, len(item.Attendees))
			for _, attendee := range item.Attendees {
				value := firstNonEmpty(strings.TrimSpace(attendee.EmailAddress.Address), strings.TrimSpace(attendee.EmailAddress.Name))
				if value != "" {
					attendees = append(attendees, value)
				}
			}
			result = append(result, remoteCalendarEvent{
				ID: item.ID, Title: firstNonEmpty(strings.TrimSpace(item.Subject), "Untitled event"),
				Location: item.Location.DisplayName, StartsAt: start, EndsAt: end,
				AllDay: item.IsAllDay, Attendees: attendees, Notes: item.BodyPreview,
			})
		}
		next = ""
		if page.NextLink != "" {
			checked, err := trustedExternalNextLink(next, page.NextLink, s.externalURLs.microsoftGraph)
			if err != nil {
				return nil, err
			}
			next = checked
		}
	}
	return result, nil
}

func (s *Service) fetchMicrosoftContacts(ctx context.Context, token string) ([]remoteContact, error) {
	query := url.Values{
		"$top":    {"500"},
		"$select": {"id,displayName,emailAddresses,homePhones,mobilePhone,companyName,notes"},
	}
	next := s.externalURL(s.externalURLs.microsoftGraph, "/v1.0/me/contacts", query)
	var result []remoteContact
	for next != "" {
		var page struct {
			Value []struct {
				ID             string `json:"id"`
				DisplayName    string `json:"displayName"`
				EmailAddresses []struct {
					Address string `json:"address"`
				} `json:"emailAddresses"`
				HomePhones  []string `json:"homePhones"`
				MobilePhone string   `json:"mobilePhone"`
				CompanyName string   `json:"companyName"`
				Notes       string   `json:"notes"`
			} `json:"value"`
			NextLink string `json:"@odata.nextLink"`
		}
		if err := s.getExternalJSON(ctx, next, token, "Microsoft Contacts", &page); err != nil {
			return nil, err
		}
		for _, item := range page.Value {
			email := ""
			if len(item.EmailAddresses) > 0 {
				email = strings.TrimSpace(item.EmailAddresses[0].Address)
			}
			if item.ID == "" || email == "" {
				continue
			}
			phone := strings.TrimSpace(item.MobilePhone)
			if phone == "" && len(item.HomePhones) > 0 {
				phone = strings.TrimSpace(item.HomePhones[0])
			}
			result = append(result, remoteContact{
				ID: item.ID, Name: firstNonEmpty(strings.TrimSpace(item.DisplayName), email),
				Email: email, Phone: phone, Company: item.CompanyName, Notes: item.Notes,
			})
		}
		next = ""
		if page.NextLink != "" {
			checked, err := trustedExternalNextLink(next, page.NextLink, s.externalURLs.microsoftGraph)
			if err != nil {
				return nil, err
			}
			next = checked
		}
	}
	return result, nil
}

func (s *Service) storeRemoteCalendars(ctx context.Context, accountID string, calendars []remoteCalendar) error {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.clock()
	hasPrimary := false
	for _, calendar := range calendars {
		hasPrimary = hasPrimary || calendar.IsPrimary
	}
	var existingPrimary string
	err = tx.QueryRowContext(ctx, `SELECT id FROM calendars WHERE account_id = ? ORDER BY is_primary DESC, rowid LIMIT 1`, accountID).Scan(&existingPrimary)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE calendars SET is_primary = 0 WHERE account_id = ?", accountID); err != nil {
		return err
	}
	for calendarIndex, calendar := range calendars {
		primary := calendar.IsPrimary || (!hasPrimary && calendarIndex == 0)
		localID, found, err := externalLocalID(ctx, tx, accountID, "calendar", "", calendar.ID)
		if err != nil {
			return err
		}
		if !found && calendar.IsPrimary && existingPrimary != "" {
			localID, found = existingPrimary, true
		}
		if !found {
			localID, err = security.NewID("cal")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO calendars(id, account_id, name, color, is_primary)
				VALUES (?, ?, ?, ?, ?)`,
				localID, accountID, calendar.Name, calendar.Color, boolInt(primary)); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE calendars SET name = ?, color = ?, is_primary = ? WHERE id = ? AND account_id = ?`,
			calendar.Name, calendar.Color, boolInt(primary), localID, accountID); err != nil {
			return err
		}
		if err := putExternalMapping(ctx, tx, accountID, "calendar", "", calendar.ID, localID, now); err != nil {
			return err
		}
		if err := replaceRemoteEvents(ctx, tx, accountID, localID, calendar, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func replaceRemoteEvents(ctx context.Context, tx *sql.Tx, accountID, calendarID string, calendar remoteCalendar, now time.Time) error {
	seen := make(map[string]struct{}, len(calendar.Events))
	for _, event := range calendar.Events {
		seen[event.ID] = struct{}{}
		localID, found, err := externalLocalID(ctx, tx, accountID, "event", calendar.ID, event.ID)
		if err != nil {
			return err
		}
		if !found {
			localID, err = security.NewID("evt")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO events(
				id, calendar_id, account_id, title, location, starts_at, ends_at,
				all_day, attendees, notes, content_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				localID, calendarID, accountID, event.Title, event.Location, formatTime(event.StartsAt),
				formatTime(event.EndsAt), boolInt(event.AllDay), encodeJSON(event.Attendees),
				event.Notes, formatTime(now)); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE events SET calendar_id = ?, account_id = ?, title = ?,
			location = ?, starts_at = ?, ends_at = ?, all_day = ?, attendees = ?, notes = ?, content_at = ?
			WHERE id = ?`,
			calendarID, accountID, event.Title, event.Location, formatTime(event.StartsAt),
			formatTime(event.EndsAt), boolInt(event.AllDay), encodeJSON(event.Attendees),
			event.Notes, formatTime(now), localID); err != nil {
			return err
		}
		if err := putExternalMapping(ctx, tx, accountID, "event", calendar.ID, event.ID, localID, now); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT remote_id, local_id FROM external_sync_records
		WHERE account_id = ? AND resource_type = 'event' AND container_id = ?`, accountID, calendar.ID)
	if err != nil {
		return err
	}
	type removedExternal struct {
		remoteID string
		localID  string
	}
	var removed []removedExternal
	for rows.Next() {
		var remoteID, localID string
		if err := rows.Scan(&remoteID, &localID); err != nil {
			rows.Close()
			return err
		}
		if _, exists := seen[remoteID]; !exists {
			removed = append(removed, removedExternal{remoteID: remoteID, localID: localID})
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range removed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM events WHERE id = ? AND account_id = ?", item.localID, accountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM external_sync_records
			WHERE account_id = ? AND resource_type = 'event' AND container_id = ? AND remote_id = ?`,
			accountID, calendar.ID, item.remoteID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) storeRemoteContacts(ctx context.Context, accountID string, contacts []remoteContact) error {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var addressBookID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM address_books WHERE account_id = ? ORDER BY rowid LIMIT 1`, accountID).Scan(&addressBookID)
	if errors.Is(err, sql.ErrNoRows) {
		addressBookID, err = security.NewID("book")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO address_books(id, account_id, name)
			SELECT ?, ?, name FROM accounts WHERE id = ?`, addressBookID, accountID, accountID)
	}
	if err != nil {
		return err
	}
	now := s.clock()
	seen := make(map[string]struct{}, len(contacts))
	for _, contact := range contacts {
		seen[contact.ID] = struct{}{}
		localID, found, err := externalLocalID(ctx, tx, accountID, "contact", "", contact.ID)
		if err != nil {
			return err
		}
		if !found {
			localID, err = security.NewID("contact")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO contacts(
				id, address_book_id, account_id, name, email, phone, company, notes, tags, content_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '[]', ?)`,
				localID, addressBookID, accountID, contact.Name, contact.Email, contact.Phone,
				contact.Company, contact.Notes, formatTime(now)); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE contacts SET address_book_id = ?, name = ?, email = ?,
			phone = ?, company = ?, notes = ?, content_at = ? WHERE id = ? AND account_id = ?`,
			addressBookID, contact.Name, contact.Email, contact.Phone, contact.Company, contact.Notes,
			formatTime(now), localID, accountID); err != nil {
			return err
		}
		if err := putExternalMapping(ctx, tx, accountID, "contact", "", contact.ID, localID, now); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT remote_id, local_id FROM external_sync_records
		WHERE account_id = ? AND resource_type = 'contact' AND container_id = ''`, accountID)
	if err != nil {
		return err
	}
	type removedExternal struct {
		remoteID string
		localID  string
	}
	var removed []removedExternal
	for rows.Next() {
		var remoteID, localID string
		if err := rows.Scan(&remoteID, &localID); err != nil {
			rows.Close()
			return err
		}
		if _, exists := seen[remoteID]; !exists {
			removed = append(removed, removedExternal{remoteID: remoteID, localID: localID})
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range removed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM contacts WHERE id = ? AND account_id = ?", item.localID, accountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM external_sync_records
			WHERE account_id = ? AND resource_type = 'contact' AND container_id = '' AND remote_id = ?`,
			accountID, item.remoteID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func externalLocalID(ctx context.Context, tx *sql.Tx, accountID, resourceType, containerID, remoteID string) (string, bool, error) {
	var localID string
	err := tx.QueryRowContext(ctx, `SELECT local_id FROM external_sync_records
		WHERE account_id = ? AND resource_type = ? AND container_id = ? AND remote_id = ?`,
		accountID, resourceType, containerID, remoteID).Scan(&localID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return localID, err == nil, err
}

func putExternalMapping(ctx context.Context, tx *sql.Tx, accountID, resourceType, containerID, remoteID, localID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO external_sync_records(
		account_id, resource_type, container_id, remote_id, local_id, updated_at
	) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(account_id, resource_type, container_id, remote_id)
	DO UPDATE SET local_id = excluded.local_id, updated_at = excluded.updated_at`,
		accountID, resourceType, containerID, remoteID, localID, formatTime(now))
	return err
}

func (s *Service) externalURL(base, path string, query url.Values) string {
	parsed, err := url.Parse(base)
	if err != nil {
		return ""
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + path
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func (s *Service) getExternalJSON(ctx context.Context, endpoint, token, resource string, destination any) error {
	if endpoint == "" {
		return &externalSyncError{resource: resource, status: http.StatusBadRequest}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	if resource == "Microsoft Calendar" {
		request.Header.Set("Prefer", `outlook.timezone="UTC"`)
	}
	response, err := s.externalHTTP.Do(request)
	if err != nil {
		return fmt.Errorf("%s request failed: %w", resource, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return &externalSyncError{resource: resource, status: response.StatusCode}
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxExternalResponseBytes+1))
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("%s returned invalid JSON: %w", resource, err)
	}
	return nil
}

func trustedExternalNextLink(previous, candidate, base string) (string, error) {
	if candidate == "" {
		return "", nil
	}
	next, nextErr := url.Parse(candidate)
	root, rootErr := url.Parse(base)
	if nextErr != nil || rootErr != nil || next.Scheme != root.Scheme ||
		!strings.EqualFold(next.Host, root.Host) {
		return "", errors.New("external API returned an untrusted pagination URL")
	}
	_ = previous
	return next.String(), nil
}

func cloneValues(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, items := range values {
		result[key] = append([]string(nil), items...)
	}
	return result
}

func validExternalColor(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 7 && value[0] == '#' {
		if _, err := strconv.ParseUint(value[1:], 16, 24); err == nil {
			return strings.ToLower(value)
		}
	}
	return "#2563d9"
}

func parseGoogleEventTime(dateTime, date string) (time.Time, bool, error) {
	if value := strings.TrimSpace(dateTime); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		return parsed, false, err
	}
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(date))
	return parsed, true, err
}

func parseMicrosoftTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New("event time is missing")
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err == nil {
		return parsed, nil
	}
	parsed, err = time.Parse("2006-01-02T15:04:05.9999999", value)
	if err == nil {
		return parsed.UTC(), nil
	}
	return time.Time{}, err
}

func firstExternalMapValue(items []map[string]any, key string) string {
	for _, item := range items {
		if value, ok := item[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
