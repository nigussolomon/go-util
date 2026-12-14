package go_notify

import "encoding/json"

type StringList []string

func (list *StringList) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*list = StringList{single}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*list = StringList(many)
	return nil
}

type RegisterDeviceDTO struct {
	Token    string `json:"token" binding:"required"`
	Platform string `json:"platform"`
	DeviceID string `json:"deviceId"`
}

type UnregisterDeviceDTO struct {
	Token string `json:"token" binding:"required"`
}

type SendPushDTO struct {
	EventID     string            `json:"eventId"`
	UserID      string            `json:"userId"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	ImageURL    string            `json:"imageUrl"`
	ClickAction string            `json:"clickAction"`
	Data        map[string]string `json:"data"`
}

type SendEmailDTO struct {
	EventID string     `json:"eventId"`
	UserID  string     `json:"userId"`
	To      StringList `json:"to" binding:"required"`
	Subject string     `json:"subject" binding:"required"`
	Text    string     `json:"text"`
	HTML    string     `json:"html"`
	CC      StringList `json:"cc"`
	BCC     StringList `json:"bcc"`
	ReplyTo string     `json:"replyTo"`
}

type NotifyHistoryDTO struct {
	Channel string `form:"channel"`
	Page    int    `form:"page"`
	Limit   int    `form:"limit"`
}
