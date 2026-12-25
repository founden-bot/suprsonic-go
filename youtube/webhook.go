package youtube

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrNotSigned is a delivery that Suprsonic did not send, or that is older than five minutes.
var ErrNotSigned = errors.New("this delivery is not signed by Suprsonic, or it is older than five minutes")

// Delivery is what your server gets when a download asked for with SendTo ends.
type Delivery struct {
	ID    string // the same at every try, so one that came twice is known
	JobID string // what SendTo answered
	Video string // the link that was asked for
	File  *File  // the finished file, or nil
	Err   *Error // why there is none, or nil
}

// WebhookSecret is what ReadWebhook checks a delivery with. It is your account's own, and stays the same.
func (c *Client) WebhookSecret(ctx context.Context) (string, error) {
	got, err := c.ask(ctx, "webhooks/secret", nil, true)
	return got.Data.Secret, err
}

// ReadWebhook reads a delivery once its signature is right (https://www.standardwebhooks.com). Answer it with any 2xx
// status: until then it is sent again for up to 18 hours.
func ReadWebhook(r *http.Request, secret string) (*Delivery, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	id, stamp := r.Header.Get("webhook-id"), r.Header.Get("webhook-timestamp")
	at, _ := strconv.ParseInt(stamp, 10, 64)
	if age := time.Since(time.Unix(at, 0)); age > 5*time.Minute || age < -5*time.Minute {
		return nil, ErrNotSigned
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil || len(key) == 0 {
		return nil, errors.New("the secret is not one of WebhookSecret")
	}
	made := hmac.New(sha256.New, key)
	made.Write([]byte(id + "." + stamp + "." + string(body)))
	right, signed := []byte("v1,"+base64.StdEncoding.EncodeToString(made.Sum(nil))), false
	for _, one := range strings.Fields(r.Header.Get("webhook-signature")) {
		signed = signed || hmac.Equal(right, []byte(one))
	}
	if !signed {
		return nil, ErrNotSigned
	}
	var said struct {
		Data    told `json:"data"`
		Credits int  `json:"credits_used"`
		Error   *struct {
			Code       string `json:"code"`
			Message    string `json:"message"`
			PaymentURL string `json:"payment_url"`
			Retriable  bool   `json:"is_retriable"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return nil, err
	}
	d := said.Data
	got := &Delivery{ID: id, JobID: d.JobID, Video: d.URL}
	if said.Error != nil {
		got.Err = &Error{Code: said.Error.Code, Message: said.Error.Message, PaymentURL: said.Error.PaymentURL, Retriable: said.Error.Retriable}
	} else {
		got.File = &File{URL: d.DownloadURL, ExpiresAt: d.ExpiresAt, Name: d.Filename, Title: d.Title, Quality: d.Quality, Duration: seconds(d.DurationSeconds), Credits: said.Credits}
	}
	return got, nil
}
