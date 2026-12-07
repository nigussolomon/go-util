package goauth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type User struct {
	ID                           uint       `gorm:"primaryKey" json:"id"`
	Email                        string     `gorm:"uniqueIndex" json:"email"`
	Phone                        string     `json:"phone"`
	Name                         string     `json:"name"`
	Password                     string     `json:"password"`
	RefreshToken                 string     `json:"-"`
	AccessToken                  string     `json:"-"`
	OTPCodeHash                  string     `json:"-"`
	OTPCodeExpiresAt             *time.Time `json:"-"`
	OTPRequestAttempts           int        `json:"-"`
	OTPLastSentAt                *time.Time `json:"-"`
	OTPLockedUntil               *time.Time `json:"-"`
	PasswordResetTokenHash       string     `json:"-"`
	PasswordResetTokenExpiresAt  *time.Time `json:"-"`
	PasswordResetAttempts        int        `json:"-"`
	PasswordResetLockedUntil     *time.Time `json:"-"`
	PasswordResetLastRequestedAt *time.Time `json:"-"`
	IsVerified                   bool       `json:"-"`
	VerifiedAt                   *time.Time `json:"-"`
	VerificationCodeHash         string     `json:"-"`
	VerificationCodeExpiresAt    *time.Time `json:"-"`
	VerificationAttempts         int        `json:"-"`
	VerificationLastSentAt       *time.Time `json:"-"`
	VerificationLockedUntil      *time.Time `json:"-"`
	LoginAttempts                int        `json:"-"`
	LoginLockedUntil             *time.Time `json:"-"`
	IsActive                     bool       `json:"-"`
}

func authTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatal(err)
	}
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestService(t *testing.T, db *gorm.DB, mutate func(*Options)) *Service {
	t.Helper()
	options := Options{DB: db, UserEntity: User{}, JWTSecret: "test-secret-0123456789abcdef0123456789"}
	if mutate != nil {
		mutate(&options)
	}
	service, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func bodyContext(method, path, body string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}

func TestRegisterLoginMeLogout(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, nil)

	registered, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if registered.AccessToken == "" || registered.RefreshToken == "" {
		t.Fatalf("tokens = %#v", registered)
	}

	loggedIn, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if loggedIn.AccessToken == "" {
		t.Fatal("login returned no access token")
	}

	claims, user, err := service.validateToken(loggedIn.AccessToken, "access")
	if err != nil || claims.UserID == "" || user == nil {
		t.Fatalf("validate = %#v, %#v, %v", claims, user, err)
	}

	meContext := bodyContextForMe()
	SetCurrentUser(meContext, &AuthUser{ID: claims.UserID, Identifier: "user@example.com"})
	me, err := service.Me(meContext)
	if err != nil || me["identifier"] != "user@example.com" {
		t.Fatalf("me = %#v, %v", me, err)
	}
	if _, ok := me["password"]; ok {
		t.Fatal("password leaked in /me")
	}

	logoutContext := bodyContextForMe()
	SetCurrentUser(logoutContext, &AuthUser{ID: claims.UserID, Identifier: "user@example.com"})
	if err := service.Logout(logoutContext); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.validateToken(loggedIn.AccessToken, "access"); err == nil {
		t.Fatal("token still valid after logout")
	}
}

func bodyContextForMe() *gin.Context {
	return bodyContext(http.MethodGet, "/auth/me", "")
}

func TestRegisterRejectsDuplicateIdentifier(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	body := `{"email":"user@example.com","password":"password123"}`

	if _, err := service.Register(bodyContext(http.MethodPost, "/auth/register", body)); err != nil {
		t.Fatal(err)
	}
	_, err := service.Register(bodyContext(http.MethodPost, "/auth/register", body))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.AuthUserAlreadyExists || appErr.StatusCode != http.StatusConflict {
		t.Fatalf("err = %#v", err)
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	_, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"nobody@example.com","password":"wrong"}`))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.AuthInvalidCredentials {
		t.Fatalf("err = %#v", err)
	}
}

// TestLoginUnknownIdentifierReturnsGenericError guards P0-4: the unknown-identifier
// fast path now burns a bcrypt comparison (equalizeLoginTiming) but must still return
// the identical generic AuthInvalidCredentials error — no account-existence leak via
// error shape, only a timing equalizer.
func TestLoginUnknownIdentifierReturnsGenericError(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	_, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"does-not-exist@example.com","password":"anything"}`))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.AuthInvalidCredentials {
		t.Fatalf("err = %#v", err)
	}
}

func TestRefreshRotatesTokens(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}

	refreshed, err := service.Refresh(bodyContext(http.MethodPost, "/auth/refresh",
		`{"refreshToken":"`+tokens.RefreshToken+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.AccessToken == tokens.AccessToken || refreshed.RefreshToken == tokens.RefreshToken {
		t.Fatal("refresh did not rotate tokens")
	}
	if _, _, err := service.validateToken(tokens.RefreshToken, "refresh"); err == nil {
		t.Fatal("old refresh token still valid after rotation")
	}
}

func TestChangePassword(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	claims, _, err := service.validateToken(tokens.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}

	context := bodyContext(http.MethodPost, "/auth/update-password",
		`{"currentPassword":"password123","newPassword":"newpassword456"}`)
	SetCurrentUser(context, &AuthUser{ID: claims.UserID, Identifier: "user@example.com"})
	if err := service.ChangePassword(context); err != nil {
		t.Fatal(err)
	}

	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`)); err == nil {
		t.Fatal("old password still works")
	}
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"newpassword456"}`)); err != nil {
		t.Fatalf("new password failed: %v", err)
	}
}

func TestMultiIdentifierLogin(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.IdentifierFields = []string{"email", "phone"}
	})
	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	claims, _, err := service.validateToken(tokens.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}

	var user User
	if err := service.db.Where("id = ?", claims.UserID).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	user.Phone = "0912345678"
	if err := service.db.Save(&user).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"0912345678","password":"password123"}`)); err != nil {
		t.Fatalf("login by phone failed: %v", err)
	}
}

func TestRegisterHooks(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.RegisterHooks = RegisterHooks{
			BeforeRegister: func(ctx *RegisterHookContext) error {
				ctx.Payload["name"] = "From hook"
				return nil
			},
		}
	})
	if _, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`)); err != nil {
		t.Fatal(err)
	}
	var user User
	if err := service.db.Where("email = ?", "user@example.com").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.Name != "From hook" {
		t.Fatalf("hook mutation not persisted: %q", user.Name)
	}
}
