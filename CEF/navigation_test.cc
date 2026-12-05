#include "navigation.h"

#include <cstdio>
#include <cstdlib>
#include <string_view>

int main() {
  const char* env = std::getenv("OPENXCMS_ENV");
  if (!env || std::string_view(env) != "DEV") return 0;

  const auto origin = WorkspaceOrigin("https://court.example.test/workspace/");
  if (origin.empty()) return 1;
  struct Example {
    const char* url;
    bool allowed;
  };
  const Example examples[] = {
      {"https://COURT.example.test:443/api/v1/me", true},
      {"https://court.example.test/workspace/#view=cases", true},
      {"https://court.example.test:444/", false},
      {"https://court.example.test.other.test/", false},
      {"https://court.example.test@other.test/", false},
      {"https://someone@court.example.test/", false},
      {"http://court.example.test/", false},
      {"file:///C:/record.html", false},
      {"data:text/plain,example", false},
      {"chrome://settings/", false},
      {"invalid", false},
  };
  for (const auto& example : examples) {
    if ((WorkspaceOrigin(example.url) == origin) != example.allowed) {
      std::fprintf(stderr, "Unexpected navigation result for %s\n", example.url);
      return 1;
    }
  }
  return 0;
}
