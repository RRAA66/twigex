// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"net/http"
	"time"

	"github.com/twigex/twigex/internal/ratelimit"
	"github.com/twigex/twigex/model"
	"github.com/twigex/twigex/tlog"
)

func (a *App) loginLimiter() ratelimit.Limiter {
	return ratelimit.New(a.Store.Auth, "login_attempt", 5, 5*time.Minute)
}

func (a *App) shareAuthLimiter() ratelimit.Limiter {
	return ratelimit.New(a.Store.Auth, "share_auth", 5, 5*time.Minute)
}

func (a *App) formSubmitLimiter() ratelimit.Limiter {
	return ratelimit.New(a.Store.Auth, "form_submit", 20, time.Minute)
}

func (a *App) formUploadLimiter() ratelimit.Limiter {
	return ratelimit.New(a.Store.Auth, "form_upload", 30, time.Minute)
}

func (a *App) appSubmitLimiter() ratelimit.Limiter {
	return ratelimit.New(a.Store.Auth, "app_submit", 20, time.Minute)
}

// checkSubmitRateLimit enforces a public submission rate limit, shared by
// Form and App Builder's own limiters, logging and wrapping a store failure
// the same way for both.
func (a *App) checkSubmitRateLimit(limiter ratelimit.Limiter, clientIP, token, logMsg string) *model.AppError {
	allowed, err := limiter.Allow(clientIP, token)
	if err != nil {
		tlog.Errorw(logMsg, "error", err)
		return model.NewAppError("server.error", http.StatusInternalServerError)
	}

	if !allowed {
		return model.NewAppError("link.rate_limited", http.StatusTooManyRequests)
	}

	return nil
}
