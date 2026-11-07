package webview

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/tituscheng/webviewgo/internal/types"
)

var accentPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func themeScript(t types.Theme) string {
	appearance := "light"
	if t.Appearance == types.AppearanceDark {
		appearance = "dark"
	}
	accent := "#000000"
	if accentPattern.MatchString(t.Accent) {
		accent = t.Accent
	}
	motion := "0"
	if t.ReducedMotion {
		motion = "1"
	}
	payload, err := json.Marshal(map[string]string{
		"appearance": appearance,
		"accent":     accent,
		"motion":     motion,
		"locale":     t.Locale,
	})
	if err != nil {
		payload = []byte(`{"appearance":"light","accent":"#000000","motion":"0","locale":""}`)
	}
	return fmt.Sprintf(`(function(){
var t=%s;
var s=document.getElementById("__wv_theme");
if(!s){s=document.createElement("style");s.id="__wv_theme";(document.head||document.documentElement).appendChild(s);}
var locale=(t.locale||"").replace(/[^\w-]/g,"");
s.textContent=":root{--wv-appearance:"+t.appearance+";--wv-accent:"+t.accent+";--wv-reduced-motion:"+t.motion+";--wv-locale:"+locale+";}";
})();`, payload)
}

func (w *webview) currentTheme() types.Theme {
	if src, ok := w.platform.(interface{ Theme() types.Theme }); ok {
		return src.Theme()
	}
	return types.Theme{Appearance: types.AppearanceLight, Accent: "#000000"}
}

// RefreshTheme re-reads the OS appearance and updates the CSS variables.
// The document-start script is replaced as well, so the next navigation
// keeps the new appearance instead of replaying the script from Init.
func (w *webview) RefreshTheme() error {
	if !w.injectTheme {
		return nil
	}
	next := themeScript(w.currentTheme())
	prev := w.themeJS
	if rep, ok := w.platform.(interface {
		ReplaceDocumentScript(prev, next string) error
	}); ok && prev != "" {
		if err := rep.ReplaceDocumentScript(prev, next); err != nil {
			return err
		}
	}
	w.mu.Lock()
	w.themeJS = next
	w.mu.Unlock()
	return w.Eval(next)
}
