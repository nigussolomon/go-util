package go_notify

const (
	// NotificationCreatedEvent is emitted to a user's socket room when a
	// notification for that user is persisted.
	NotificationCreatedEvent = "notification:created"
	fcmBatchLimit            = 500
	maxNotifyListLimit       = 100
)

var deadTokenCodes = map[string]bool{
	"messaging/registration-token-not-registered": true,
	"messaging/invalid-registration-token":        true,
	"messaging/invalid-argument":                  true,
	"messaging/mismatched-credential":             true,
}

type DevicePlatform string

const (
	PlatformAndroid DevicePlatform = "android"
	PlatformIOS     DevicePlatform = "ios"
	PlatformWeb     DevicePlatform = "web"
)

type PushPayload struct {
	Title       string
	Body        string
	ImageURL    string
	ClickAction string
	Data        map[string]string
	Android     map[string]any
	APNS        map[string]any
}

type EmailPayload struct {
	To          []string
	Subject     string
	Text        string
	HTML        string
	CC          []string
	BCC         []string
	ReplyTo     string
	Attachments []EmailAttachment
}

type EmailAttachment struct {
	Filename    string
	Content     []byte
	ContentType string
	CID         string
}

type PushResult struct {
	Token   string `json:"token"`
	Success bool   `json:"success"`
	Code    string `json:"code,omitempty"`
	Error   string `json:"error,omitempty"`
}

type SendPushResult struct {
	SuccessCount int          `json:"successCount"`
	FailureCount int          `json:"failureCount"`
	Results      []PushResult `json:"results"`
}

type NotifyHistoryQuery struct {
	UserID  string
	Channel string
	Page    int
	Limit   int
}

type ListResult struct {
	Data []Notification `json:"data"`
	Meta map[string]any `json:"meta"`
}
