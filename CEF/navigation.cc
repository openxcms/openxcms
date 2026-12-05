#include "navigation.h"

std::string WorkspaceOrigin(const CefString& url) {
  CefURLParts parts;
  if (!CefParseURL(url, parts) || CefString(&parts.scheme) != "https" ||
      !parts.host.length || parts.username.length || parts.password.length) {
    return {};
  }
  // Own the canonical origin after the URL parts go out of scope.
  return CefString(&parts.origin).ToString();
}
