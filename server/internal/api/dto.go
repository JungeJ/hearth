package api

// DTOs mirror protocol/openapi.yaml (snake_case JSON).

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type userDTO struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	AvatarColor   string `json:"avatar_color"`
	AvatarVersion int64  `json:"avatar_version"`
	TZ            string `json:"tz"`
	IsAdmin       bool   `json:"is_admin"`
	CreatedAt     int64  `json:"created_at"`
}

type tokensDTO struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	ExpiresIn    int64   `json:"expires_in"`
	User         userDTO `json:"user"`
}

type familyDTO struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	RetentionDays   int64  `json:"retention_days"`
	BatteryAlertPct int64  `json:"battery_alert_pct"`
	CreatedAt       int64  `json:"created_at"`
}

type membershipDTO struct {
	Family        familyDTO `json:"family"`
	Role          string    `json:"role"`
	SharingPaused bool      `json:"sharing_paused"`
	PausedAt      *int64    `json:"paused_at"`
	JoinedAt      int64     `json:"joined_at"`
}

type deviceDTO struct {
	ID            string `json:"id"`
	Platform      string `json:"platform"`
	Model         string `json:"model"`
	AppVersion    string `json:"app_version"`
	EngineProfile string `json:"engine_profile"`
	LastSeenAt    int64  `json:"last_seen_at"`
}

type serverInfoDTO struct {
	Version       string `json:"version"`
	MinAppVersion string `json:"min_app_version"`
	RetentionDays int    `json:"retention_days"`
}

type meDTO struct {
	User        userDTO         `json:"user"`
	Memberships []membershipDTO `json:"memberships"`
	Device      *deviceDTO      `json:"device"`
	Server      serverInfoDTO   `json:"server"`
}

type placeLiteDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

type placeDTO struct {
	ID        string  `json:"id"`
	FamilyID  string  `json:"family_id"`
	Name      string  `json:"name"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	RadiusM   int64   `json:"radius_m"`
	Icon      string  `json:"icon"`
	CreatedAt int64   `json:"created_at"`
	CreatedBy string  `json:"created_by"`
	// Audience is "all" or "some"; MemberIDs lists the members a "some" place applies to (empty for "all").
	Audience  string   `json:"audience"`
	MemberIDs []string `json:"member_ids"`
}

type locationDTO struct {
	Lat             float64  `json:"lat"`
	Lon             float64  `json:"lon"`
	AccuracyM       *float64 `json:"accuracy_m"`
	SpeedMps        *float64 `json:"speed_mps"`
	HeadingDeg      *float64 `json:"heading_deg"`
	AltitudeM       *float64 `json:"altitude_m"`
	BatteryPct      *int64   `json:"battery_pct"`
	BatteryCharging *bool    `json:"battery_charging"`
	RecordedAt      int64    `json:"recorded_at"`
	Source          string   `json:"source"`
	Stationary      bool     `json:"stationary"`
}

type deviceInfoDTO struct {
	Platform   string `json:"platform"`
	Model      string `json:"model"`
	AppVersion string `json:"app_version"`
}

type memberSummaryDTO struct {
	User            userDTO        `json:"user"`
	Role            string         `json:"role"`
	SharingPaused   bool           `json:"sharing_paused"`
	PausedAt        *int64         `json:"paused_at"`
	State           string         `json:"state"`
	CurrentPlace    *placeLiteDTO  `json:"current_place"`
	StationarySince *int64         `json:"stationary_since"`
	LastSeenAt      int64          `json:"last_seen_at"`
	LastLocation    *locationDTO   `json:"last_location"`
	BatteryPct      *int64         `json:"battery_pct"`
	BatteryCharging bool           `json:"battery_charging"`
	DistanceM       *float64       `json:"distance_m"`
	Device          *deviceInfoDTO `json:"device"`
}

type memberListDTO struct {
	Members []*memberSummaryDTO `json:"members"`
}

type feedEntryDTO struct {
	ID          int64          `json:"id"`
	Kind        string         `json:"kind"`
	ActorUserID *string        `json:"actor_user_id"`
	ActorName   *string        `json:"actor_name"`
	Message     string         `json:"message"`
	Payload     map[string]any `json:"payload"`
	CreatedAt   int64          `json:"created_at"`
}

type feedListDTO struct {
	Entries     []*feedEntryDTO `json:"entries"`
	UnreadCount int             `json:"unread_count"`
}

type heartbeatResponseDTO struct {
	PingRequested bool            `json:"ping_requested"`
	UnreadCount   int             `json:"unread_count"`
	Notifications []*feedEntryDTO `json:"notifications"`
	MinAppVersion string          `json:"min_app_version"`
}

type ingestResponseDTO struct {
	Accepted      int  `json:"accepted"`
	Deduped       int  `json:"deduped"`
	PingRequested bool `json:"ping_requested"`
}

type locationInDTO struct {
	Lat             float64  `json:"lat"`
	Lon             float64  `json:"lon"`
	AccuracyM       *float64 `json:"accuracy_m"`
	SpeedMps        *float64 `json:"speed_mps"`
	HeadingDeg      *float64 `json:"heading_deg"`
	AltitudeM       *float64 `json:"altitude_m"`
	BatteryPct      *int64   `json:"battery_pct"`
	BatteryCharging *bool    `json:"battery_charging"`
	RecordedAt      int64    `json:"recorded_at"`
	Source          string   `json:"source"`
	Stationary      bool     `json:"stationary"`
	IdempotencyKey  string   `json:"idempotency_key"`
}

type locationBatchDTO struct {
	Points []locationInDTO `json:"points"`
}

type historyDTO struct {
	Points []locationDTO `json:"points"`
}

type timelineBlockDTO struct {
	Place *placeLiteDTO `json:"place"`
	From  int64         `json:"from"`
	To    int64         `json:"to"`
	Dwell int64         `json:"dwell"`
}

type timelineDTO struct {
	Date   string             `json:"date"`
	Blocks []timelineBlockDTO `json:"blocks"`
}

type placeStatsDTO struct {
	Date    string                `json:"date"`
	Members []placeStatsMemberDTO `json:"members"`
}

type placeStatsMemberDTO struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Dwell       int64  `json:"dwell"`
}

type acceptedDTO struct {
	Status string `json:"status"`
}

type wsTicketDTO struct {
	Ticket    string `json:"ticket"`
	ExpiresIn int    `json:"expires_in"`
}

type healthDTO struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	DB      string `json:"db,omitempty"`
}

type serverConfigDTO struct {
	MinAppVersion  string        `json:"min_app_version"`
	HistoryMaxDays int           `json:"history_max_days"`
	VAPIDPublicKey string        `json:"vapid_public_key,omitempty"`
	PrivateMap     privateMapDTO `json:"private_map"`
	Registration   string        `json:"registration"` // "open" | "invite"
}

type privateMapDTO struct {
	Available bool        `json:"available"`
	Bounds    *[4]float64 `json:"bounds"`     // [west, south, east, north]
	UpdatedAt *string     `json:"updated_at"` // RFC3339, file mtime
}

type joinInfoDTO struct {
	FamilyName string `json:"family_name"`
	ExpiresAt  int64  `json:"expires_at"`
}

type inviteDTO struct {
	InviteCode string `json:"invite_code"`
	ExpiresAt  int64  `json:"expires_at"`
}

type heartbeatRequestDTO struct {
	BatteryPct      *int64 `json:"battery_pct"`
	BatteryCharging bool   `json:"battery_charging"`
	AppVersion      string `json:"app_version"`
}

// privateMapAreaDTO is one selectable area of the private map catalogue.
type privateMapAreaDTO struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Bounds   [4]float64 `json:"bounds"` // [west, south, east, north]
	EstBytes int64      `json:"est_bytes"`
}

type privateMapJobDTO struct {
	State      string   `json:"state"` // idle | running | failed | done
	Areas      []string `json:"areas"`
	DoneBytes  int64    `json:"done_bytes"`
	TotalBytes int64    `json:"total_bytes"`
	StartedAt  *string  `json:"started_at"`
	Error      *string  `json:"error"`
}

// privateMapStatusDTO is GET /map/private (and the body of the owner actions).
type privateMapStatusDTO struct {
	Available bool                `json:"available"`
	Areas     []string            `json:"areas"`
	Bounds    *[4]float64         `json:"bounds"`
	UpdatedAt *string             `json:"updated_at"`
	SizeBytes int64               `json:"size_bytes"`
	Build     *string             `json:"build"`
	Job       privateMapJobDTO    `json:"job"`
	Catalogue []privateMapAreaDTO `json:"catalogue"`
}
