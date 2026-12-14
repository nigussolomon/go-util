package go_notify

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"
)

type firebaseMessenger struct {
	client *messaging.Client
}

func (m *firebaseMessenger) SendEach(ctx context.Context, messages []*messaging.Message) (*messaging.BatchResponse, error) {
	return m.client.SendEach(ctx, messages)
}

func newMessenger(opts *FCMOptions) (Messenger, error) {
	app := opts.App
	if app == nil {
		if opts.ProjectID == "" || opts.ClientEmail == "" || opts.PrivateKey == "" {
			return nil, fmt.Errorf("go-notify: fcm.enabled requires App or projectId + clientEmail + privateKey")
		}
		credentials, err := json.Marshal(map[string]string{
			"type":         "service_account",
			"project_id":   opts.ProjectID,
			"client_email": opts.ClientEmail,
			"private_key":  opts.PrivateKey,
		})
		if err != nil {
			return nil, err
		}
		app, err = firebase.NewApp(context.Background(), &firebase.Config{ProjectID: opts.ProjectID},
			option.WithCredentialsJSON(credentials))
		if err != nil {
			return nil, err
		}
	}
	client, err := app.Messaging(context.Background())
	if err != nil {
		return nil, err
	}
	return &firebaseMessenger{client: client}, nil
}

func buildMessage(token string, payload PushPayload) *messaging.Message {
	message := &messaging.Message{Token: token}
	if payload.Title != "" || payload.Body != "" || payload.ImageURL != "" {
		message.Notification = &messaging.Notification{
			Title:    payload.Title,
			Body:     payload.Body,
			ImageURL: payload.ImageURL,
		}
	}
	if len(payload.Data) > 0 {
		message.Data = payload.Data
	}
	if len(payload.Android) > 0 {
		message.Android = &messaging.AndroidConfig{}
		applyAndroid(message.Android, payload.Android)
	}
	if len(payload.APNS) > 0 {
		// The Go Firebase SDK exposes APNS as a typed config; opaque maps are
		// intentionally not forwarded (documented divergence from nest-util).
		message.APNS = &messaging.APNSConfig{}
	}
	if payload.ClickAction != "" {
		message.Webpush = &messaging.WebpushConfig{FCMOptions: &messaging.WebpushFCMOptions{Link: payload.ClickAction}}
		if message.Android == nil {
			message.Android = &messaging.AndroidConfig{}
		}
		message.Android.Notification = &messaging.AndroidNotification{ClickAction: payload.ClickAction}
	}
	return message
}

// applyAndroid/apns keep opaque consumer maps out of the public surface while
// still forwarding a small, documented set of fields used by nest-util.
func applyAndroid(config *messaging.AndroidConfig, values map[string]any) {
	if v, ok := values["priority"].(string); ok {
		config.Priority = v
	}
	if v, ok := values["ttl"].(string); ok {
		if duration, err := time.ParseDuration(v); err == nil {
			config.TTL = &duration
		}
	}
}
