# stage1-mvp-p5 第 5 輪審查紀錄

基準 SHA：45946951de832467899917faa0e05f07e04c559f
受審 SHA：6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa

**本輪通過，另有 1 項改善建議。** 第 4 輪 B9、S7、S8 均已修正，未發現符合草案第 4.4 節雙層阻塞條件的問題。

本輪採完整差異審查，未套用 `3C` 確認輪的範圍限制。

## 一、問題清單

### [建議] S9－初始 PAT 清單載入期間核發失敗，清單會持續顯示載入中

**證據**

- `frontend/src/components/AgentBridgeView.tsx:96-100,127-149`：取消清單請求後，舊請求不再更新載入狀態。
- `frontend/src/components/AgentBridgeView.tsx:242-278`：核發開始時取消清單請求，僅成功時重新載入。失敗時只設定錯誤訊息與解除忙碌狀態。
- `frontend/src/components/AgentBridgeView.tsx:503-509,533-558`：名稱欄位允許輸入純空白，清單載入期間仍可核發，重新載入按鈕僅於清單狀態為 `error` 時出現。
- `backend/internal/application/authsvc/service.go:265-268`：後端明確拒絕去除空白後為空字串的權杖名稱。

**實測重現**

以 `node -e` 在記憶體內轉譯受審版本的 `AgentBridgeView.tsx`，模擬 React Hooks、延遲初始清單回應與核發失敗，執行結束碼為 0，取得以下狀態。

```text
name ""
{
  gets: 1,
  aborted: true,
  display: '載入個人權杖清單中...',
  retry: false,
  error: 'token name is required'
}
```

此為元件邏輯重現，尚未經真實 Chromium 與後端整合重現。

**判定**

核發失敗會顯示錯誤訊息，且使用者可以重新進入頁面恢復清單。未發現權限繞過、資料損毀或已核准驗收案例失敗，不符合第二層重大三條件中的第三項。

建議在核發失敗且原清單請求已取消時重新載入清單，並補上失敗路徑的回歸測試。

## 二、前輪問題對抗查證

| 項目 | 判定 | 查證證據 |
|---|---|---|
| B9 延遲清單覆蓋新核發 PAT | 已修正 | `frontend/src/components/AgentBridgeView.tsx:96-100,127-149,242-271,282-300` 統一清單請求版本及取消機制，核發與撤銷成功後重新讀取。 |
| B9 回歸測試有效性 | 通過 | `frontend/e2e/race-isolation.spec.ts:773-839` 延遲第一次 GET，實際核發、撤銷，再透過後端 API 核對 `revoked_at` 與有效權杖數量。 |
| S7 Gate 類型相容性 | 已修正 | `frontend/src/components/GateInboxView.tsx:6-13,102-109` 保留六種決策節點相容類型，與 `backend/internal/application/gate/service.go:666-675` 一致。 |
| S8 切換 Gate 後殘留綁定內容 | 已修正 | `frontend/src/components/GateInboxView.tsx:182-187` 切換類型時同步清除綁定輸入及錯誤。 |
| B8 偏好載入失敗造成設定覆寫 | 維持修正 | `frontend/src/components/AgentBridgeView.tsx:102-125,193-215,343` 保留載入狀態檢查及既有 `custom_config`。 |

## 三、完成條件與交接紀錄

依 `docs/plan/stage1-mvp-plan.md:97` 核對 P5 授權範圍及完成條件。

以下紀錄檔路徑均相對於 `../ai-sdlc-team-platform-records/stage1-mvp/`。

| 檢查項目 | 結果 | 證據 |
|---|---|---|
| 分支及基準版本 | 相符 | `git rev-parse origin/feat/stage1-mvp-p5-web-docker 'stage1-mvp-base-v6^{commit}'` exit 0，兩者分別符合受審版本及基準版本。 |
| 修改範圍 | 通過 | `git diff --stat 45946951 6cadafaa` exit 0，共 30 個檔案、7,783 行新增，均在授權範圍內。 |
| 紅燈證據 | 相符 | `red-p5.md:9-14,28-29` 記錄兩個指定案例於紅燈版本失敗。 |
| Web 核心流程 | 通過 | `frontend/e2e/stage1-mvp.spec.ts:332-430` 涵蓋登入、決策節點、BU 隔離、Agent 切換、PAT、交接包及稽核鏈。 |
| Docker 真實入口 | 通過 | `backend/internal/e2e/p5_docker_compose_test.go:128-148,184-239,280-299` 驗證獨立環境、健康檢查、SPA、資料庫與 seed、代理路由及清理。 |
| 完整驗收 | 相符 | `acceptance-run-p5.md:5-12,22-23,103-108` 記錄 19/19 通過，受測版本相符。 |
| 交接紀錄 | 相符 | `handoff-p5.md:3-8,12-20,106-136` 所列版本、前輪修正及測試統計與本輪取得的證據一致。 |

另核對 Docker 測試相較紅燈版本的修改。變更包括隔離宿主機環境變數，以及將清理失敗從警告提升為測試錯誤，未發現移除核心驗收斷言或降低驗收標準。

證據為 `git diff 7e25ed5 6cadafaa -- backend/internal/e2e/p5_docker_compose_test.go` exit 0，以及該檔案第 69–107、136–144 行。

## 四、驗證結果

### 本輪獨立執行

| 指令或檢查 | 實測結果 |
|---|---|
| `git diff --quiet HEAD --` | exit 0，追蹤中的檔案與受審版本一致 |
| `git diff --check 45946951 6cadafaa` | exit 0 |
| `git diff --quiet 7e25ed5 6cadafaa -- frontend/e2e/stage1-mvp.spec.ts docs/acceptance/stage1-mvp.tests.md` | exit 0，紅燈瀏覽器測試及驗收清單無差異 |
| `git log --format='%h %(trailers:key=Refs,key=Phase,separator=%x20)' 45946951..6cadafaa` | exit 0，7 筆提交均具正確 `Refs` 與 `Phase` |
| `cd frontend && node node_modules/typescript/bin/tsc --noEmit --incremental false` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| `python3 -B -c` 解析既有 JUnit XML | exit 0，統計與交接紀錄一致 |
| `node -e` 元件失敗路徑模擬 | exit 0，重現 S9 |

### 既有驗收產物獨立解析

資料來源為 `.scratch/ac-runs/0d74337b/` 下的兩份 XML。

| 報告 | Suites | Tests | Failures | Errors | Skipped |
|---|---:|---:|---:|---:|---:|
| `go-junit.xml` | 17 | 125 | 0 | 0 | 0 |
| `playwright-junit.xml` | 2 | 7 | 0 | 0 | 0 |

兩份報告分別包含 `TestS1MVP_S07_2_DockerComposeStackHealthAndRouting` 與 `S1MVP_S07_1_WebControlPlaneE2E`。

上述統計來自本輪直接解析既有測試產物，未重新執行完整測試。

## 五、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `npm run build` | 會寫入 `frontend/dist`。 |
| `npx playwright test` | 會建置前端及 Go 執行檔、建立測試資料庫 schema、寫入測試產物。依據 `frontend/e2e/global-setup.ts:9-16`、`frontend/e2e/stage1-mvp.spec.ts:196-215`。 |
| `bash scripts/verify-phase.sh`、`go vet ./...`、`go test -race -count=1 ./...` | 涉及編譯快取、資料庫與容器操作。已獨立執行其中的格式檢查。 |
| `docker compose up -d --build` | 會建立映像檔、容器、網路及 volume。 |
| `ac_trace.py --run` | 會執行完整測試並寫入驗收產物。 |
| `git fetch` | 會更新 Git 參照。本輪僅核對本機既有遠端追蹤參照。 |
| 真實 Google OIDC、外部 LLM | `handoff-p5.md:134-136` 已揭露未驗證，未納入本階段指定驗收案例。 |

以上項目因嚴格唯讀或階段範圍限制未重新執行，不將既有執行紀錄列為本輪親自重跑的結果。

## 六、試跑觀察

- macOS 的 Git 呼叫出現 `/tmp/xcrun_db-*` 快取建立遭拒訊息。後續指定版本的唯讀差異檢查、提交紀錄及參照核對均取得 exit 0，未影響判讀。
- 第 4 輪 B9 修正已涵蓋成功核發後的清單一致性。S9 顯示取消請求後的失敗復原仍有改善空間，建議後續補測。
- 本輪未修改任何檔案，未執行 Git 寫入操作。

審查結論：通過