package webview

import (
	"context"

	"github.com/tituscheng/webviewgo/internal/types"
)

// Decision is the outcome of a navigation policy check.
type Decision = types.Decision

const (
	DecisionAllow        = types.DecisionAllow
	DecisionDeny         = types.DecisionDeny
	DecisionOpenExternal = types.DecisionOpenExternal
	DecisionDownload     = types.DecisionDownload
)

// PolicyFunc classifies a navigation. A nil policy allows every URL.
type PolicyFunc = types.PolicyFunc

// Download describes a file the webview refused to display.
type Download = types.Download

// DialogHandler answers dialogs while running headless.
type DialogHandler = types.DialogHandler

// Appearance is the OS light or dark setting.
type Appearance = types.Appearance

const (
	AppearanceLight = types.AppearanceLight
	AppearanceDark  = types.AppearanceDark
)

// Theme is injected as CSS variables when InjectTheme is set.
type Theme = types.Theme

// WindowState is the geometry stored for RestoreWindow.
type WindowState = types.WindowState

// LoginPredicate reports whether a sign-in flow is finished.
type LoginPredicate = types.LoginPredicate

// Capturer takes a picture or PDF of the current document.
type Capturer interface {
	CapturePNG(ctx context.Context) ([]byte, error)
	PrintPDF(ctx context.Context) ([]byte, error)
}
