# 規劃書：readme-update（v1）

- **Topic**：`readme-update`
- **目標**：依 `readme-guide`（`https://readme-guide.com/skill.md`，`web-app` / `zh-TW` 範本）重寫 [README.md](file:///Users/eason/playground/project/ai-sdlc-team-platform/README.md)，並依專案實際架構與協作流程繪製兩張高解析度 PNG 圖檔嵌入 `## 畫面` 區塊。
- **使用範圍與原則**：
  - 單階段 `readme-update-p1`（分支：`feat/readme-update-p1-docs`，worktree：`../ai-sdlc-team-platform-readme-p1`）
  - 允許修改／新增檔案：`README.md`、`docs/images/architecture.png`、`docs/images/workflow.png`
  - 禁止修改任何程式碼、腳本、設定檔、測試檔或建立 `LICENSE` 檔
  - 純文件與圖檔變更，不改變系統行為，依 `bdd-acceptance` 規則跳過 BDD 紅綠燈流程
- **使用者確認項目**：
  1. 目標專案：`ai-sdlc-team-platform`（公司內部私有庫，省略 `## 授權`）
  2. 專案類型：`web-app`（`zh-TW` 範本）
  3. 專案狀態：`開發中`
  4. 作者與聯絡：`平台工程團隊｜有問題請至 GitHub Issues 提報`
  5. 線上展示與畫面：無線上網址（省略 `## 線上展示`），改繪製架構圖與流程圖 PNG 嵌入 `## 畫面`
  6. 測試帳號：列出唯讀開發測試帳號 `audit.viewer@example.com`（註明僅限本機 `DEV_MOCK_LOGIN=true` 模式）
- **驗證指令與完成條件**：
  1. `npx --yes readme-guide@latest check README.md --type web-app --lang zh-TW --json` 達 `0 errors, 0 warnings`（若有任何保留警告需附明確理由）且 `skippedRules` 為空，另附不帶 `--json` 之最終摘要行
  2. 以視覺讀圖確認 `docs/images/architecture.png` 與 `docs/images/workflow.png` 清晰無亂碼、無重疊裁切且與實作 100% 一致
  3. 不遺留任何 `readme-guide` 暫存檔於 repo 內
  4. 經獨立唯讀 Codex 審查通過後依 `git-branch-workflow` 4.5–4.7 整合
