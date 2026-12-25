package dataarea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"openxcms/internal/store"
)

// Email uses a deployment-controlled HTTPS mail API. It never accepts a
// recipient, endpoint or message body from the browser.
type Email struct {
	Endpoint, Token, From, Origin string
	Replica                       *store.Replica
}

func (e Email) Validate() error {
	for _, address := range []string{e.Endpoint, e.Origin} {
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
			return errors.New("invalid data mail URL")
		}
	}
	if _, err := mail.ParseAddress(e.From); err != nil || e.Token == "" || e.Replica == nil {
		return errors.New("incomplete data mail settings")
	}
	return nil
}

func (e Email) Send(ctx context.Context, id, user, key string) error {
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	var address string
	err := e.Replica.Pool.QueryRow(ctx, `SELECT email FROM app_user WHERE user_id=$1 AND kind='staff' AND status='active'`, user).Scan(&address)
	if err != nil {
		return err
	}
	to, err := mail.ParseAddress(address)
	if err != nil {
		return errors.New("invalid staff email")
	}
	return e.sendLink(ctx, client, id, to.Address, key)
}

func (e Email) sendLink(ctx context.Context, client *http.Client, id, address, key string) error {
	link := strings.TrimRight(e.Origin, "/") + "/data/#" + id
	body, err := json.Marshal(map[string]any{"from": e.From, "to": []string{address}, "subject": "OPEN x CMS", "text": link})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.Header.Set("Idempotency-Key", key)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("data mail refused")
	}
	return nil
}
