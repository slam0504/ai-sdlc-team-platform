本輪需修正：發現 1 項授權規則檢查遭跳過的阻塞問題。判定依據為草案第 4.4 節第一層「安全／權限缺陷」。

基準 SHA：391eb58a318d1a0dfd2f82be0b564d863b5929a5
受審 SHA：6a68467675f4c191c0f28c72f989d89efc704f8e

**問題清單**

1. **[阻塞] `platform_admin` 的 Gate 允許分支跳過 `CustomCheck`。**  
   `backend/internal/adapters/authz/action_rules.go:161–167` 在 Gate 符合 `PlatformAdminAllowedGates` 時直接回傳 `nil`，因此不會執行同檔 `195–198` 的附加授權檢查。

   具體靜態反例：取得 `DefaultActionRules()`，替 `gate:read` 加上永遠回傳 `auth.ErrForbidden` 的 `CustomCheck`，再透過 `NewAuthorizerWithRules` 建立授權器。具有相符 BU 權限的 `platform_admin` 請求 `role_grant` Gate 時，仍會在第 167 行取得允許結果。預設規則確實使用此分支，見同檔 `85–88`；自訂表會原樣承接檢查函式，見 `authorizer.go:26–36`。

   目前預設表未設定 `CustomCheck`，所以這不是已證實的預設行為回歸；但新增的規則替換入口會忽略明確指定的拒絕條件，屬權限缺陷。應讓此允許分支繼續執行附加檢查，並新增上述拒絕案例的回歸測試。既有擴充測試僅涵蓋 `custom:export`，未涵蓋此組合，見 `action_rules_test.go:328–364`。本反例由讀檔確認，未動態執行。

2. **[建議] 補齊撤權重放測試的 `Save` 計數斷言。**  
   `security_invariants_test.go:293–312` 僅比較 `LockScope`、`Get` 次數，未比較 `Save`；交接紀錄 `handoff-p3.md:10` 則宣稱撤權重送也驗證三者均為零。建議補上斷言或收窄交接文字。未授權寫入測試本身已有三者比較，見 `security_invariants_test.go:258–261`。

**驗證結果**

以下皆為本次實際執行的唯讀檢查：

- SHA、祖先關係與工作區核對：inline Python 檢查 exit 0，輸出 `HEAD and base ancestry: PASS`、`status porcelain: ''`。
- 修改範圍：同一檢查 exit 0，確認共 20 個檔案，全部位於允許的三個 adapter 目錄；既有測試檔未修改。符合 `docs/plan/simplify-flexibility-refactor-plan.md:85` 的階段範圍。
- 行數與去重：inline Python 檢查 exit 0；非測試 Go 檔最大為 `decision_commands.go` 的 355 行；指定重複函式及 `platform.New*` 薄轉發呼叫均無匹配。
- 靜態 import 掃描：exit 0；application 未引用 adapters，domain 未引用 adapters／application／ports。這是原始碼檢查，未替代編譯驗證。
- `gofmt -l backend/internal/adapters/authz backend/internal/adapters/httpapi backend/internal/adapters/mcp`：exit 0，空輸出。
- `git diff --check 391eb58 6a68467`：exit 0，無 diff 格式問題。
- `ac_trace.py --verify-chain`，使用指定的 `acceptance-approval-v1.md`：exit 0，輸出「結論：通過」。
- `ac_trace.py --coverage-only`，使用既有規格、核准紀錄與測試清單：exit 0，19 個案例、19 列對照，無發現；工具明示這不是測試驗收。
- 解析 `.scratch/m3-junit/` 的兩份 XML：exit 0；Go 155、Playwright 8 個 testcase，合計 163 個，無 failure／error／skipped，包含 19 個 `S1MVP` 案例。這與 `.scratch/m3-r1-verify.log:14–17` 相符，屬既有產物核對。

讀檔另確認共用冪等流程先執行 `prepare` 才呼叫 runner，見 `idempotency_http.go:48–61`；Gate 決策的授權與作者排除檢查位於共用流程之前，見 `gate_handler.go:239–265`。新增 spy 包裝實際 PostgreSQL store，並非以 mock 直接取代冪等行為，見 `security_invariants_test.go:34–46、55–59`。

**未驗證項目與原因**

- 未重跑 `bash scripts/verify-phase.sh`、Go race／定向測試：會產生編譯快取或暫存產物，整合測試亦會寫入資料庫或操作 Docker，不符合本次嚴格唯讀限制。
- 未執行 `npm ci`、前端 build、完整 acceptance 與 `ac_trace.py --run --regression`：會寫入相依套件、建置結果、JUnit 或執行紀錄。
- 未動態執行上述 `CustomCheck` 反例；阻塞判定依具體控制流程，不宣稱已有失敗測試輸出。
- 未連線確認遠端推送狀態。`handoff-p3.md:5` 的已推送敘述仍屬交接方陳述。
- 已保存的 JUnit 可證明其記錄內容；本次未獨立重現交接宣稱的完整測試執行與 race 結果。

**試跑觀察**

系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取遭 sandbox 拒絕，但相關讀取及 diff 檢查仍回傳 exit 0。一次 heredoc 指令因 shell 無法建立暫存檔而以 exit 1 結束，後續改用 `python3 -B -c` 完成檢查。未升權、未修改檔案，也未執行 git 寫入。

審查結論：需修正