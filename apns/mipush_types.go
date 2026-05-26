package apns

type miPushRequest struct {
	RegistrationID        string `json:"registration_id"`
	RestrictedPackageName string `json:"restricted_package_name"`
	Title                 string `json:"title,omitempty"`
	Description           string `json:"description,omitempty"`
	Payload               string `json:"payload,omitempty"`
	PassThrough           int    `json:"pass_through,omitempty"`
}

type miPushResponse struct {
	Result      string `json:"result"`
	Code        int    `json:"code"`
	Description string `json:"description"`
	Data        string `json:"data"`
	Info        string `json:"info"`
}
