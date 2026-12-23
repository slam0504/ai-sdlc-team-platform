本輪需修正：格式檢查通過，但 README 與圖表仍有兩項行為描述不符合實作，未達規劃要求的圖文一致性完成條件。

基準 SHA：2ea462b53dc79db9492ac6115091f6aae36fe5b4
受審 SHA：21b64acf59c1c565faedc76f0cbfa676bbd6e128

**問題清單**

1. **[阻塞] 將 PAT 描述成「一次性權杖」，混淆顯示次數與使用次數。**  
   `README.md:23`、架構圖第三層「身分與權限」（嵌入於 `README.md:9`）、流程圖 Step 04（嵌入於 `README.md:13`）均使用「一次性」描述。實作僅在核發時回傳明文；後續驗證讀取權杖資料，檢查撤銷、期限與持有人狀態，沒有使用後消耗權杖的處理（`backend/internal/application/authsvc/service.go:180`、`:258`；`backend/internal/domain/identity/types.go:203`）。UI 明確寫的是「此明文權杖僅顯示一次」（`frontend/src/components/AgentBridgeView.tsx:478`）。  
   請同步改成「明文僅顯示一次、到期或撤銷前可重複使用的 PAT」。這是文件修正，不應修改權杖實作。圖表尚未符合 `../ai-sdlc-team-platform-records/readme-update/plan.md:19` 的實作一致性條件，依第一層判定阻塞。

2. **[阻塞]「所有操作皆寫入不可變稽核軌跡」超出目前實作。**  
   `README.md:15` 宣稱所有操作均記錄；流程圖 Step 05 亦寫「所有決策變更、簽核與 Agent 行為」及「全量事件」。反例是共用 AI 問答：handler 呼叫服務後直接回傳答案，服務執行知識檢索與推論後回傳，沒有寫入 Event Store（`backend/internal/adapters/httpapi/collab_handler.go:64`；`backend/internal/application/collab/service.go:87`、`:114`、`:138`）。已核對實際路由與認證 middleware，也沒有補上統一事件寫入（`backend/cmd/server/main.go:318`、`:336`；`backend/internal/adapters/httpapi/auth_handler.go:69`）。  
   請將文字與流程圖限定為目前確實寫入 Event Store 的事件範圍；勿為配合文件擴增程式功能。同樣未達上述圖表一致性完成條件，依第一層判定阻塞。

3. **[建議] 補充測試資料庫的準備方式。**  
   `README.md:65` 的測試步驟沒有說明 `TEST_DATABASE_URL`。E2E 預設連至宿主機 `127.0.0.1:54329/sdlc_test`，並建立測試 schema（`frontend/e2e/stage1-mvp.spec.ts:17`、`:197`）；目前 Compose 未將 PostgreSQL 埠號發布至宿主機（`docker-compose.yml:2`）。建議補上可重現的資料庫前置條件。此處未實跑測試，不宣稱測試失敗；連線失敗也會明確報錯，未符合第二層重大三條件，列為建議。

**驗證結果**

- 使用 `/Library/Developer/CommandLineTools/usr/bin/git` 執行：
  - `diff --check <基準> <受審>`：exit 0，無輸出。
  - `merge-base --is-ancestor <基準> <受審>`：exit 0。
  - `status --porcelain`：exit 0，輸出為空。
  - `rev-parse HEAD` 與本機 `origin/feat/readme-update-p1-docs`：exit 0，均符合受審版本。
- `git diff --name-status <基準> <受審>`：僅修改 `README.md`、新增兩張指定 PNG，符合規劃允許範圍；未變更程式、設定或測試（規劃書 `:7–9`）。
- 直接執行已安裝的 `readme-guide` **0.1.0** CLI，避免 `npx` 安裝及快取寫入：
  - JSON 模式：exit 0，`errors: 0`、`warnings: 0`、`projectFilesFound: true`、`skippedRules: []`。
  - 文字模式：exit 0，摘要為「✔ 沒有發現問題（0 個錯誤、0 個警告）」。
- 唯讀 Node 檢查：`.env.example` 共 23 個變數，README 表格亦為 23 個，無缺漏或額外項目。
- 已實際讀取兩張圖：架構圖為 2560×1520、流程圖為 2560×1280，文字可辨識，未見明顯重疊或裁切；內容一致性問題如上。
- 唯讀測試帳號的角色、BU 範圍符合種子資料（`README.md:29`；`seed/mock_directory.yaml:93–105`）。
- commit 包含 `Refs: readme-update-plan-v1` 與 `Phase: readme-update-p1`，符合交接記載（`git log -1 --format=full`，exit 0）。

**未驗證項目與原因**

- 未執行 `npx --yes readme-guide@latest ...`：可能下載套件及寫入快取；本輪僅重現本機 0.1.0 的結果，未確認其是否為目前最新版。
- 未執行 `bash scripts/verify-phase.sh`：其中 `go vet`、`go test -race` 涉及建置快取及可能的測試寫入（`scripts/verify-phase.sh:15–19`）。
- 未執行 `npm ci`、`npm run build`、`npm run test:e2e`：會安裝依賴、建立產物或寫入測試資料庫；E2E 明確建立 schema 與後端執行檔（`frontend/e2e/stage1-mvp.spec.ts:200–208`）。`npm run typecheck` 亦未獨立重跑。
- 未執行 README 的 clone、複製 `.env` 與 Docker 啟動步驟，因其會寫入檔案或改變執行環境。
- 未連線查證遠端實際頂端；本輪僅確認本機遠端追蹤參照，不能據此獨立證明交接所述推送已完成。

**試跑觀察**

- 初次使用 `/usr/bin/git` 出現 `xcrun` 嘗試建立 `/tmp/xcrun_db-*` 的拒絕訊息。改用實際 Git 執行檔後，檢查均無該訊息；未要求提升權限。
- 交接紀錄 `:8` 記載繪圖暫存腳本曾置於 `/tmp`，與本次提供的暫存目錄規則不符。本輪未驗證其歷史建立或刪除過程，請整合者記錄此流程偏差。
- 全程未修改檔案，未執行 git 寫入操作。

審查結論：需修正