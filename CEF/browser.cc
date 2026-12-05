#include <windows.h>
#include <shlobj.h>

#include <cstdlib>
#include <string>

#include "build_config.h"
#include "include/cef_app.h"
#include "include/cef_client.h"
#include "include/cef_sandbox_win.h"
#include "navigation.h"

namespace {

class CourtClient final : public CefClient,
                          public CefRequestHandler,
                          public CefResourceRequestHandler,
                          public CefContextMenuHandler,
                          public CefLifeSpanHandler {
 public:
  explicit CourtClient(const std::string& origin) : origin_(origin) {}

  CefRefPtr<CefRequestHandler> GetRequestHandler() override { return this; }
  CefRefPtr<CefContextMenuHandler> GetContextMenuHandler() override { return this; }
  CefRefPtr<CefLifeSpanHandler> GetLifeSpanHandler() override { return this; }

  bool OnBeforeBrowse(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>,
                      CefRefPtr<CefRequest> request, bool, bool) override {
    return WorkspaceOrigin(request->GetURL()) != origin_;
  }

  bool OnOpenURLFromTab(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>,
                        const CefString& target, cef_window_open_disposition_t,
                        bool) override {
    return WorkspaceOrigin(target) != origin_;
  }

  CefRefPtr<CefResourceRequestHandler> GetResourceRequestHandler(
      CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>, CefRefPtr<CefRequest>,
      bool is_navigation, bool, const CefString&, bool&) override {
    // Navigation redirects must obey the same rule as links and typed URLs.
    if (is_navigation) return this;
    return nullptr;
  }

  void OnResourceRedirect(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>,
                          CefRefPtr<CefRequest>, CefRefPtr<CefResponse>,
                          CefString& destination) override {
    if (WorkspaceOrigin(destination) != origin_) destination = "about:blank";
  }

  bool OnBeforePopup(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>, int,
                     const CefString&, const CefString&, cef_window_open_disposition_t,
                     bool, const CefPopupFeatures&, CefWindowInfo&,
                     CefRefPtr<CefClient>&, CefBrowserSettings&,
                     CefRefPtr<CefDictionaryValue>&, bool*) override {
    return true;
  }

  void OnBeforeContextMenu(CefRefPtr<CefBrowser>, CefRefPtr<CefFrame>,
                           CefRefPtr<CefContextMenuParams>,
                           CefRefPtr<CefMenuModel> menu) override {
    menu->Clear();
  }

  void OnBeforeClose(CefRefPtr<CefBrowser>) override { CefQuitMessageLoop(); }

 private:
  const std::string origin_;
  IMPLEMENT_REFCOUNTING(CourtClient);
};

class CourtApp final : public CefApp, public CefBrowserProcessHandler {
 public:
  CefRefPtr<CefBrowserProcessHandler> GetBrowserProcessHandler() override { return this; }

  bool OnAlreadyRunningAppRelaunch(CefRefPtr<CefCommandLine>, const CefString&) override {
    return true;  // Keep the existing window and ignore launch arguments.
  }

  void OnContextInitialized() override {
    const std::string origin = WorkspaceOrigin(kWorkspaceUrl);
    if (!origin.empty()) {
      CefWindowInfo window;
      window.SetAsPopup(nullptr, std::string("OPEN x CMS - ") + kBuildId);
      window.runtime_style = CEF_RUNTIME_STYLE_ALLOY;
      CefRefPtr<CourtClient> client = new CourtClient(origin);
      if (CefBrowserHost::CreateBrowserSync(window, client, kWorkspaceUrl,
                                            CefBrowserSettings(), nullptr, nullptr)) {
        opened = true;
        return;
      }
    }
    CefQuitMessageLoop();
  }

  bool opened = false;

 private:
  IMPLEMENT_REFCOUNTING(CourtApp);
};

}  // namespace

CEF_BOOTSTRAP_EXPORT int RunWinMain(HINSTANCE instance, LPWSTR, int, void* sandbox,
                                    cef_version_info_t*) {
  if (!sandbox) return EXIT_FAILURE;

  CefMainArgs args(instance);
  const int child_result = CefExecuteProcess(args, nullptr, sandbox);
  if (child_result >= 0) return child_result;

  CefSettings settings;
  settings.command_line_args_disabled = true;
  settings.log_severity = LOGSEVERITY_DISABLE;
  PWSTR local_app_data = nullptr;
  if (FAILED(SHGetKnownFolderPath(FOLDERID_LocalAppData, 0, nullptr, &local_app_data))) {
    return EXIT_FAILURE;
  }
  const std::wstring root = std::wstring(local_app_data) + L"\\OpenXCMS\\CEF\\" +
                            CefString(kBuildId).ToWString();
  CoTaskMemFree(local_app_data);
  CefString(&settings.root_cache_path) = root;

  CefRefPtr<CourtApp> app = new CourtApp();
  if (!CefInitialize(args, settings, app, sandbox)) return CefGetExitCode();
  CefRunMessageLoop();
  const bool opened = app->opened;
  app = nullptr;
  CefShutdown();
  return opened ? EXIT_SUCCESS : EXIT_FAILURE;
}
