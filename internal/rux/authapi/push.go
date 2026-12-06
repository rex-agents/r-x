package authapi

import "time"

// Web Push (docs/rux/notifications.md):
//
//	GET    /api/push/key              PushKey
//	POST   /api/push/subscribe        PushSubscribe → PushDevice
//	DELETE /api/push/subscribe        {"endpoint"}
//	GET    /api/push/devices          [PushDevice] (?endpoint=E marks that one "this")
//	PATCH  /api/push/devices/{id}     {"label"?, "prefs"?} → PushDevice
//	DELETE /api/push/devices/{id}     revoke
//	POST   /api/push/test             {"id"?, "endpoint"?} → [PushResult]
//	POST   /api/push/viewing          {"view"?, "endpoint"?, "route", "thread"?, "project"?, "lead"?, "visible"}

// PushKey is the authority's VAPID public key (base64url, uncompressed P-256), the
// applicationServerKey a browser subscribes with.
type PushKey struct {
	PublicKey string `json:"public_key"`
}

// PushPrefs are one device's notification choices. Projects, when set, limits notifications to
// threads in those projects (ids); the lead always notifies.
type PushPrefs struct {
	Input    bool     `json:"input"`
	Finished bool     `json:"finished"`
	Errors   bool     `json:"errors"`
	Projects []string `json:"projects,omitempty"`
}

// DefaultPushPrefs turns every kind on, for every project.
func DefaultPushPrefs() PushPrefs { return PushPrefs{Input: true, Finished: true, Errors: true} }

// PushSubscribe is the body of POST /api/push/subscribe: PushSubscription.toJSON() plus a label.
type PushSubscribe struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Label     string     `json:"label,omitempty"`
	UserAgent string     `json:"user_agent,omitempty"`
	Prefs     *PushPrefs `json:"prefs,omitempty"` // kept from an earlier subscription of this endpoint when unset
}

// PushDevice is a registered device as the API shows it: never its endpoint or keys.
type PushDevice struct {
	ID           string    `json:"id"`
	Label        string    `json:"label"`
	UserAgent    string    `json:"user_agent,omitempty"`
	Service      string    `json:"service"` // the push service's host: fcm.googleapis.com, web.push.apple.com, …
	Prefs        PushPrefs `json:"prefs"`
	Created      time.Time `json:"created"`
	LastSent     time.Time `json:"last_sent,omitzero"`
	LastError    string    `json:"last_error,omitempty"`
	FailingSince time.Time `json:"failing_since,omitzero"` // every push since then has failed; dropped after 7 days
	This         bool      `json:"this,omitempty"`         // the device whose endpoint the request named
}

// PushResult is one device's outcome of POST /api/push/test.
type PushResult struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status int    `json:"status,omitempty"` // the push service's HTTP status
	Error  string `json:"error,omitempty"`
	Gone   bool   `json:"gone,omitempty"` // the push service said 404/410, so the device was dropped
}

// Push notification kinds.
const (
	PushInput    = "input"
	PushFinished = "finished"
	PushError    = "error"
	PushTest     = "test"
)

// PushNote is a notification: the JSON payload a device's service worker gets, and what an
// authority forwards to the others in its pack (POST /quorum/push).
type PushNote struct {
	Kind        string `json:"kind"` // input, finished, error, test
	Title       string `json:"title"`
	Body        string `json:"body"`
	Tag         string `json:"tag"` // collapses a thread's notifications on the device
	URL         string `json:"url"` // the address to open: /next/?lead=1 (the lead's chat), /next/?thread=ID, or /next/
	Thread      string `json:"thread,omitempty"`
	Project     string `json:"project,omitempty"` // id
	ProjectName string `json:"project_name,omitempty"`
	Authority   string `json:"authority,omitempty"` // whose thread it is
	Direct      bool   `json:"direct,omitempty"`    // an agent the user talks to: the lead, a manager, a thread they started or messaged
	TS          int64  `json:"ts"`                  // unix ms
}

// PushContact is GET/PUT /api/push/contact: the VAPID contact push services see (the JWT's
// "sub"), authority.json "push_contact". Default is true while it's unset and the default.
type PushContact struct {
	Contact string `json:"contact"`
	Default bool   `json:"default"`
}
