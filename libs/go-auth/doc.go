// Package goauth provides authentication for Gin applications: register,
// login, refresh with single-session token rotation, logout, current-user,
// password change, OTP login, password reset, account verification, assisted
// onboarding, RBAC (roles/permissions), user management, API keys, IP rate
// limiting, and per-account login lockout.
//
// RegisterRoutes wires the full /auth endpoint surface; JWTMiddleware,
// Require, OnboardingJWTMiddleware, and CurrentUser integrate with Gin.
package goauth
