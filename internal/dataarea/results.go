package dataarea

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"openxcms/internal/configarea"
)

// devCookie is the workspace API's development session (internal/api).
const devCookie = "natcms_dev_user"

// MountResults passes the binder's reads of reports and table rows to the
// workspace API as the binder's own viewer. The browser's workspace session
// is neither used nor changed, so a clerk's open workspace stays theirs.
// workspace is the API's address and base, as http://127.0.0.1:8095/workspace.
func MountResults(root *http.ServeMux, auth configarea.Auth, workspace *url.URL) {
	base := *workspace
	base.Path = strings.TrimSuffix(base.Path, "/") + "/"
	pass := func(path func(*http.Request) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			configarea.ServeProtected(w, r, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				v, ok := admitted(w, r, auth)
				if !ok {
					return
				}
				proxy := httputil.ReverseProxy{
					Rewrite: func(p *httputil.ProxyRequest) {
						p.Out.URL = base.JoinPath("api/v1", path(r))
						p.Out.URL.RawQuery = r.URL.RawQuery
						p.Out.Host = base.Host
						p.Out.Header = http.Header{"Cookie": {devCookie + "=" + v.UserID}}
					},
					ModifyResponse: func(res *http.Response) error {
						res.Header = http.Header{"Content-Type": res.Header["Content-Type"]}
						return nil
					},
					ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) },
				}
				proxy.ServeHTTP(w, r)
			}))
		}
	}
	root.HandleFunc("GET /data/api/v1/reports/{id}", pass(func(r *http.Request) string { return "reports/" + url.PathEscape(r.PathValue("id")) }))
	root.HandleFunc("GET /data/api/v1/table-rows", pass(func(*http.Request) string { return "table-rows" }))
}
