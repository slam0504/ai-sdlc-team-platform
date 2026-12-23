# stage1-mvp-p5 第 1 輪審查紀錄

基準 SHA：45946951de832467899917faa0e05f07e04c559f  
受審 SHA：f5dabdff8f6e39676a5fe349c1c3114a5cd0095a

**本輪需修正，共 5 項阻塞、2 項建議。** 主要問題涉及完整驗收缺漏、部署安全性、測試資料庫隔離及跨帳號資料顯示風險。

審查依據為工作流草案第 4.4 節第 131–165 行。本輪為首次完整審查，適用雙層阻塞判定。

## 一、問題清單

### [阻塞] B1 — 未達 P5 全量 19 案驗收完成條件

**判定依據：第一層，完成條件未達。**

- `docs/plan/stage1-mvp-plan.md:97` 明定 P5 必須通過兩項 S07 案例及全量 19 案 `ac_trace.py --run`。
- `../ai-sdlc-team-platform-records/stage1-mvp/handoff-p5.md:3,8` 僅記載指定兩案的部分驗收。
- `../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md:1-15` 明載部分驗收、2/2 通過，且不能用於 4.6／4.7。
- 實際解析 `.scratch/ac-runs/f0b721b2/` 下兩份 JUnit XML，分別只有一項測試。

部分驗收 exit 3 本身不代表兩案失敗。問題在於目前交付證據不足以證明全量完成條件已達成。

**修正要求**：依 `docs/plan/stage1-mvp-plan.md:68-84` 執行不帶 `--cases` 的完整驗收，補齊綁定最新受審版本的報告及交接紀錄。

### [阻塞] B2 — Compose 公開的預設簽章金鑰繞過正式環境設定檢查

**判定依據：第一層，安全缺陷。**

- `docker-compose.yml:27-34` 無條件提供固定的 `JWT_SECRET`、`COOKIE_SECRET` 預設值。
- `backend/cmd/server/main.go:101-121` 在 staging／production 檢查金鑰是否缺漏及長度是否至少 32 bytes。
- `backend/cmd/server/main.go:222,235,261` 實際使用這些金鑰驗證 JWT、簽發 Session 及處理 OIDC Cookie。
- `.env.example:16-23` 宣告正式環境須提供正式金鑰。

當使用者只設定 `APP_ENV=production` 而漏設金鑰時，Compose 仍會注入公開且符合長度要求的固定值，使後端原有的拒絕啟動機制失效。

**修正要求**：移除 Compose 的固定簽章金鑰預設值，讓既有後端依環境處理缺漏設定。補測 staging／production 未提供金鑰時必須拒絕啟動，development 仍可正常啟動。

### [阻塞] B3 — 本地部署預設對外開放可直接登入的開發環境

**判定依據：第一層，安全與權限缺陷。**

- `docs/plan/stage1-mvp-plan.md:56-57` 指定本地入口為 `http://localhost:8080`。
- `docker-compose.yml:27-31,62-63` 預設啟用 development、mock login，且 Web port 未限定宿主機 IP。
- `backend/internal/adapters/httpapi/auth_handler.go:257-272` 開發登入端點使用輸入的電子郵件執行登入。
- `frontend/e2e/stage1-mvp.spec.ts:243-251,332-340` 實際使用電子郵件登入取得不同角色身分。

目前 Compose 的連接埠設定會將開發登入入口發布至宿主機所有介面。可連線的其他裝置可能直接使用已知測試帳號登入，實際外部可達性仍取決於宿主機防火牆及網路環境。

**修正要求**：本地部署預設綁定 `127.0.0.1:${WEB_PORT:-8080}:80`，並補上連接埠綁定設定的自動化檢查。

### [阻塞] B4 — Docker E2E 可能對外部資料庫執行 migration 與 seed

**判定依據：第一層，資料安全及測試隔離缺陷。**

- `backend/internal/e2e/p5_docker_compose_test.go:47-52` 將宿主機 `os.Environ()` 傳給 Docker Compose。
- `backend/internal/e2e/p5_docker_compose_test.go:74-85` 測試僅覆寫 Web port、執行環境、開發登入及 LLM provider，未隔離 `DATABASE_URL`。
- `docker-compose.yml:29` 優先採用外部傳入的完整資料庫連線字串。
- `backend/cmd/server/main.go:176-178,193-196,396-405` 啟動時對該連線執行 migration 及載入目錄資料。
- `backend/internal/adapters/directory/seed_loader.go:72,93` 實際呼叫 `UpsertBusinessUnit`、`UpsertUser`。

隨機 Compose project name 能隔離容器與具名 volume，但無法隔離外部 `DATABASE_URL`。若宿主機環境或專案 `.env` 已設定外部資料庫，驗收可能寫入非測試資料庫，也可能因既有資料而產生錯誤的驗收結果。

**修正要求**：測試必須明確指定獨立 Compose PostgreSQL 服務及測試連線設定，避免繼承外部資料庫設定。補測宿主機存在 `DATABASE_URL` 時仍使用獨立測試資料庫。

### [阻塞] B5 — 登出或切換 BU 後，舊請求可能覆寫新身分的資料

**判定依據：第一層，權限及資料隔離缺陷。**

- `frontend/src/App.tsx:43-52` 登出清除目前狀態，但未取消或作廢既有非同步請求。
- `frontend/src/App.tsx:96-109` 載入事業部後直接更新清單及目前 BU。
- `frontend/src/App.tsx:117-152` 請求完成後直接寫入 nodes、edges、gates，未核對目前使用者及 BU。
- `frontend/src/App.tsx:196-203,215-220` 允許切換 BU 或登出。
- `frontend/src/components/DecisionBoardView.tsx:336-352` 直接呈現傳入節點的標題、摘要及可見群組。

可由程式路徑推導下列情境：帳號 A 發出載入請求，尚未完成即登出，再由帳號 B 登入。若 A 的回應較晚抵達，仍可將 A 的資料寫入目前畫面。切換 BU 時也存在相同的回應順序問題。

後端授權檢查無法防止前端重新呈現先前已合法取得的資料。本項由靜態程式查核成立，尚未進行瀏覽器競態重現。

**修正要求**：讓請求結果綁定發出時的登入身分及 BU，於登出、切換身分或 BU 時作廢舊請求並清除舊資料。補上延遲回應的跨帳號及跨 BU 自動化測試。

### [建議] S1 — Compose 清理失敗仍可能回報測試成功

- `backend/internal/e2e/p5_docker_compose_test.go:87-95` 的 `docker compose down -v --remove-orphans` 失敗時只執行 `t.Logf`。
- `docs/acceptance/stage1-mvp.md:128` 要求測試結束自動清理容器及測試 volume。

建議清理失敗時使用 `t.Errorf`，使驗收結果能反映殘留資源問題。目前沒有取得本次實際清理失敗的證據，故列為建議。

### [建議] S2 — Playwright 可能驗收到舊版建置產物

- `frontend/e2e/stage1-mvp.spec.ts:15,139-149` 直接讀取既有 `frontend/dist`。
- `frontend/e2e/stage1-mvp.spec.ts:196-211` 測試準備階段只建置 Go Server。
- `frontend/playwright.config.ts:1-16` 未設定前端建置程序。
- `scripts/run-acceptance-tests.sh:30-36` 直接執行 Playwright。

如果修改前端原始碼後未重新建置，可能測到舊版 SPA。交接紀錄有記載本次已執行建置，沒有證據顯示本輪使用舊產物。

建議由 P5 授權範圍內的 Playwright 設定或測試準備程序確保建置產物與當前原始碼一致。

## 二、驗證結果

### 本輪實際執行

| 檢查項目 | 實測結果 |
|---|---|
| `git rev-parse stage1-mvp-base-v6^{commit} origin/feat/stage1-mvp origin/feat/stage1-mvp-p5-web-docker HEAD` | 本機 tag、遠端追蹤參照及 HEAD 均與指定版本相符 |
| `git diff --shortstat 45946951..f5dabdff` | 27 files changed, 6050 insertions |
| `git diff --check 45946951..f5dabdff` | exit 0 |
| `git diff --quiet f5dabdff --` | exit 0，追蹤檔案與受審版本一致 |
| 排除 P5 授權路徑後執行 `git diff --quiet 45946951 f5dabdff` | exit 0，未發現越界修改 |
| `git diff --exit-code 7e25ed51 f5dabdff -- frontend/e2e backend/internal/e2e docs/acceptance` | exit 0，最終紅燈版本至受審版本測試檔無差異 |
| `gofmt -l backend` | exit 0，無未格式化檔案 |
| `node frontend/node_modules/typescript/bin/tsc -p frontend --noEmit --incremental false` | exit 0 |
| `ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` | exit 0，v1 核准紀錄通過 |
| `rg -n 'localStorage\|console\.log' frontend/src` | exit 1，零筆命中 |
| Python `xml.etree.ElementTree` 解析現存 JUnit XML | 最終紅燈兩案均失敗，部分驗收兩案均通過，無 skipped |

### 紅燈與測試有效性查核

1. **紅燈證據成立。** `../ai-sdlc-team-platform-records/stage1-mvp/red-p5.md:9-14,24` 記載測試指令 exit 1 及對應執行目錄。實際讀取 `.scratch/ac-runs/209e7284/go-junit.xml:2`，失敗原因為 `/healthz` 無法連線，另於 `playwright-junit.xml:14-22` 確認找不到登入欄位。
2. **事件名稱修正具程式依據。** `git diff d39fda0 7e25ed5 -- frontend/e2e` 顯示將 `DecisionNodeCreated` 修正為 `DecisionNodeProposed`，與 `backend/internal/domain/decision/events.go:16-17` 及 `aggregate_test.go:57` 一致，未發現藉此放寬斷言。
3. **兩案部分驗收有實際結果。** `.scratch/ac-runs/f0b721b2/go-junit.xml:2`、`playwright-junit.xml:1-4` 均為 tests=1、failures=0、skipped=0。
4. **瀏覽器測試有實際核心操作。** `frontend/e2e/stage1-mvp.spec.ts:196-241,332-430` 包含獨立 PostgreSQL schema、真實 Go Server、UI 建立節點、跨 BU 來源檢查、Agent 切換、PAT 核發撤銷及稽核鏈驗證。
5. **測試清單符合追加限制。** `docs/acceptance/stage1-mvp.tests.md:22-23` 僅追加兩案，`git diff --numstat` 顯示該檔新增 2 行、刪除 0 行。

## 三、未驗證項目與原因

本輪遵守嚴格唯讀限制，以下項目未重新執行。

| 項目 | 原因 |
|---|---|
| `npm ci`、`npm run build` | 會寫入依賴目錄及 `dist` |
| `bash scripts/verify-phase.sh` | 包含 Go 建置快取、資料庫測試及 Docker E2E |
| `go vet ./...`、`go test -race -count=1 ./...` | 可能寫入快取、測試產物及資料庫 |
| `npx playwright test` | 會建立 schema、編譯執行檔及寫入測試結果 |
| `docker compose up -d --build`、`down -v` | 會變更容器、映像檔、網路及 volume |
| `ac_trace.py --run` 完整 19 案 | 會建立驗收目錄、JUnit XML、報告並執行有副作用的測試 |
| Google OIDC、外部推論服務 | 交接紀錄已列為未驗證，且需要外部環境 |
| 遠端即時分支頂端 | 未執行 `git fetch`，僅核對現有遠端追蹤參照 |

交接紀錄所述的建置及 Go 全套測試 exit 0 均屬階段執行者提供的結果，本輪未獨立重跑。B2–B5 的風險判定依據為實際程式及設定檔，未對外部環境執行破壞性重現。

## 四、試跑觀察

- 規劃書 `docs/plan/stage1-mvp-plan.md:67-84,97` 同時列有最終整合驗收及 P5 全量驗收要求。後續派工應明列 P5 送審前需附完整 19 案報告，避免部分驗收被誤認為已滿足階段完成條件。
- 本機 `/usr/bin/git` 觸發 Xcode 暫存快取寫入並遭唯讀沙箱拒絕。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後，版本及差異檢查正常完成，`git diff --check` exit 0。
- 本輪未修改檔案、未執行 Git 寫入操作。修正後須依草案第 4.4 節第 5 點，以最新受審版本重新查核受影響項目。

審查結論：需修正