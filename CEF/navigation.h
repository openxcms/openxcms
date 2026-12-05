#pragma once

#include <string>

#include "include/cef_parser.h"

// Returns an empty string for invalid URLs, non-HTTPS schemes and userinfo.
std::string WorkspaceOrigin(const CefString& url);
