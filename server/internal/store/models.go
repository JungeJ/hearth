package store

import "database/sql"

type User struct {
	ID            string
	Username      string
	PasswordHash  string
	DisplayName   string
	AvatarColor   string
	AvatarPath    string
	AvatarVersion int64
	TZ            string
	IsAdmin       bool
	CreatedAt     int64
}

type Family struct {
	ID              string
	Name            string
	InviteCodeHash  string
	InviteExpiresAt int64
	RetentionDays   int64
	BatteryAlertPct int64
	CreatedAt       int64
}

type Membership struct {
	UserID        string
	FamilyID      string
	Role          string
	SharingPaused bool
	PausedAt      *int64
	FeedReadAt    int64
	JoinedAt      int64
}

type Device struct {
	ID                  string
	UserID              string
	Platform            string
	Model               string
	AppVersion          string
	EngineProfile       string
	LastSeenAt          int64
	LastBatteryPct      *int64
	LastBatteryCharging bool
	LastConn            *string
	LastWifiSSID        *string
	LastWifiAt          *int64
}

type Location struct {
	ID              int64
	UserID          string
	Lat             float64
	Lon             float64
	AccuracyM       *float64
	SpeedMps        *float64
	HeadingDeg      *float64
	AltitudeM       *float64
	BatteryPct      *int64
	BatteryCharging *bool
	RecordedAt      int64
	ServerAt        int64
	Source          string
	Stationary      bool
	IdempotencyKey  string
	// Coarse marks an OwnTracks fix too inaccurate to place the member, or one a GPS fix replaced
	// (stored, never displayed). Pending marks a fix hidden while an iPhone GPS burst runs
	// (locations.coarse 2; shown again if the burst finds no fix). Both are exported.
	Coarse  bool
	Pending bool

	// Wi-Fi anchoring. WifiHash is the keyed BSSID hash; RawLat/RawLon hold the phone's own
	// fix when Lat/Lon were pinned to a place. WifiSSID, AnchorPlaceID and Conn are transient (never stored).
	WifiHash      string
	RawLat        *float64
	RawLon        *float64
	WifiSSID      string
	AnchorPlaceID string
	// Conn is the OwnTracks connectivity code ("w", "m", "o"; transient, "" for web points).
	Conn string
}

type Place struct {
	ID        string
	FamilyID  string
	Name      string
	Lat       float64
	Lon       float64
	RadiusM   int64
	Icon      string
	CreatedBy string
	CreatedAt int64
	// Audience is "all" (every member) or "some" (only MemberIDs; empty = nobody).
	Audience  string
	MemberIDs []string
}

// AppliesTo reports whether the place applies to the member.
func (p *Place) AppliesTo(userID string) bool {
	if p.Audience != "some" {
		return true
	}
	for _, id := range p.MemberIDs {
		if id == userID {
			return true
		}
	}
	return false
}

type MemberState struct {
	UserID          string
	State           string
	CurrentPlaceID  *string
	StationarySince *int64
	LastLocationID  *int64
	UpdatedAt       int64
}

type PlaceEvent struct {
	ID         int64
	PlaceID    string
	UserID     string
	Kind       string
	OccurredAt int64
	Lat        float64
	Lon        float64
}

type Notification struct {
	ID          int64
	FamilyID    string
	ActorUserID *string
	Kind        string
	Message     string
	Payload     string
	CreatedAt   int64
}

type PingRequest struct {
	ID           int64
	TargetUserID string
	RequestedBy  string
	CreatedAt    int64
	ExpiresAt    int64
	FulfilledAt  *int64
}

type RefreshToken struct {
	ID          string
	UserID      string
	TokenHash   string
	ExpiresAt   int64
	RotatedFrom *string
	Revoked     bool
	CreatedAt   int64
	ReplacedBy  *string // set when this token was rotated into another
	RotatedAt   *int64
}

func nullInt64(v int64, ok bool) *int64 {
	if !ok {
		return nil
	}
	return &v
}

func nullFloat64(v float64, ok bool) *float64 {
	if !ok {
		return nil
	}
	return &v
}

func nullString(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	v := s.String
	return &v
}

func scanNullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func scanNullFloat(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}
