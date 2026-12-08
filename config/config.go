package config

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	UserTypeAdmin   = 1
	UserTypeStudent = 2

	TypeAdmin   = UserTypeAdmin
	TypeStudent = UserTypeStudent

	AdminRoleAdmin       = 1
	AdminRoleHeadTeacher = 2
	AdminRoleTeacher     = 3
	AdminRoleAccounts    = 4

	StatusActive   = 1
	StatusInactive = 2
	StatusBan      = 3

	NoticeGeneral = 1
	NoticeEvent   = 2
	NoticeHoliday = 3

	AttendancePresent  = 1
	AttendanceAbsent   = 2
	AttendanceLate     = 3
	AttendanceLeave    = 4
	AttendanceUnmarked = 5

	AttendanceAccessAllowed = 1

	AttendanceSheetOpen   = 1
	AttendanceSheetClosed = 2

	HistoryActive    = 1
	HistoryCompleted = 2
	HistoryLeft      = 3

	ResultPublished   = 1
	ResultUnpublished = 2

	ResultPassed = 1
	ResultFailed = 2

	MaxForgotPasswordRequests = 5
	MaxOTPAttempts            = 5
	OTPExpirySeconds          = 5 * 60
	ResetTokenTTL             = 5 * 60
	RecoverySessionTTL        = 5 * 60
	ForgotPasswordCooldown    = 24 * 60 * 60

	ForgotPasswordIPWindowSeconds  = 10 * 60
	MaxForgotPasswordRequestsPerIP = 20
)

type Config struct {
	AppName  string
	AppEnv   string
	AppPort  string
	Timezone string

	DBName     string
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	CookieName      string
	StoragePath     string
	MaxUploadMB     int
	PaginationLimit int

	SMSEnabled bool
	SMSAPIKey  string
	SMSAPIURL  string

	RecoverySecret       string
	RecoveryCookieSecure bool

	CORSAllowedOrigins []string
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	c := &Config{
		AppName:  get("APP_NAME", "school-backend-api"),
		AppEnv:   get("APP_ENV", "development"),
		AppPort:  get("APP_PORT", "4000"),
		Timezone: get("APP_TIMEZONE", "Asia/Dhaka"),

		DBName:     get("DB_NAME", "school_db"),
		DBHost:     get("DB_HOST", "127.0.0.1"),
		DBPort:     get("DB_PORT", "3306"),
		DBUser:     get("DB_USER", "root"),
		DBPassword: os.Getenv("DB_PASSWORD"),

		RedisAddr:     get("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword: get("REDIS_PASSWORD", ""),
		RedisDB:       getIntAllowZero("REDIS_DB", 0),

		CookieName:      get("COOKIE_NAME", "school_session"),
		StoragePath:     get("STORAGE_PATH", "./storage"),
		MaxUploadMB:     getInt("MAX_UPLOAD_MB", 20),
		PaginationLimit: getInt("PAGINATION_LIMIT", 50),

		SMSEnabled: getBool("SMS_ENABLED", false),
		SMSAPIKey:  os.Getenv("SMS_API_KEY"),
		SMSAPIURL:  os.Getenv("SMS_API_URL"),

		RecoverySecret:       os.Getenv("RECOVERY_SECRET"),
		RecoveryCookieSecure: getBool("RECOVERY_COOKIE_SECURE", true),

		CORSAllowedOrigins: splitList(get("CORS_ALLOWED_ORIGINS", "http://localhost:5173")),
	}

	if strings.EqualFold(c.AppEnv, "production") {
		if len(c.RecoverySecret) < 32 {
			return nil, errors.New("RECOVERY_SECRET must be at least 32 bytes in production")
		}
		if !c.RecoveryCookieSecure {
			return nil, errors.New("RECOVERY_COOKIE_SECURE must be true in production")
		}
		if c.SMSEnabled && (strings.TrimSpace(c.SMSAPIURL) == "" || strings.TrimSpace(c.SMSAPIKey) == "") {
			return nil, errors.New("SMS_API_URL and SMS_API_KEY are required when SMS_ENABLED=true")
		}
	}

	return c, nil
}

func get(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func getInt(k string, d int) int {
	if v := os.Getenv(k); v != "" {
		n, err := strconv.Atoi(v)

		if err == nil && n > 0 {
			return n
		}
	}
	return d
}

func getIntAllowZero(k string, d int) int {
	if v := os.Getenv(k); v != "" {
		n, err := strconv.Atoi(v)

		if err == nil && n >= 0 {
			return n
		}
	}
	return d
}

func getBool(k string, d bool) bool {
	if v := os.Getenv(k); v != "" {
		b, err := strconv.ParseBool(v)

		if err == nil {
			return b
		}
	}
	return d
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
