# Workflow Records & Trial Log (`ai-sdlc-team-platform`)

本分支（`workflow-records`）專責保存 `git-branch-workflow` 與 `bdd-acceptance` 之持久紀錄（核准紀錄、紅燈／綠燈驗收報告、交接紀錄、獨立審查紀錄與試跑紀錄），永不合併進 `main`。

## 紀錄目錄結構
- `stage1-mvp/acceptance-approval-v<N>.md`：BDD 驗收規格核准紀錄
- `stage1-mvp/red-p<N>.md`：各階段紅燈證據
- `stage1-mvp/handoff-p<N>.md`：各階段交接紀錄
- `stage1-mvp/review-p<N>-r<M>.md`：獨立唯讀審查紀錄
- `stage1-mvp/acceptance-run-p<N>.md`：階段整合／完整驗收報告

## 試跑紀錄

| 日期 | 角色 | 草案小節 | 發生什麼事 | 怎麼處理 |
|---|---|---|---|---|
| 2026-12-23 | 整合者 | 2.3 / 3 | 新建專案尚無遠端，依規範停下詢問使用者 `origin` 設定 | 使用者選擇本機 bare repo `/Users/eason/playground/project/ai-sdlc-team-platform.git` 作為 `origin`，完整套用 `git-branch-workflow` |
| 2026-12-23 | 整合者 | 4.3 / 5.1 | P3 階段分支前兩筆已推送 commit（`1e03db3`、`d070bdf`）因以多組 `-m` 傳入 `Refs:` 與 `Phase:` 致中間夾有空行，Git 未辨識 `Refs` trailer（`review-p3-r1.md` B3） | 依草案不改寫已推送歷史以保留 `red-p3.md` 紅燈祖先綁定；於試跑紀錄與 `handoff-p3.md` 留痕，要求 R2 及後續所有階段 commit 一律使用 `--trailer "Refs: stage1-mvp-plan-v1" --trailer "Phase: ..."` 並以 `git log --format` 實測驗證，4.5 squash commit 亦由 `verify-trailers.sh --msg-file` 把關 |
| 2026-12-23 | 整合者 | 4.3 / 4.4 | P4 新增 `backend/cmd/server/main_test.go` 驗證組合根與生產環境防護，原規劃書僅明列 `backend/cmd/server/main.go`（`review-p4-r1.md` B4），且規劃書 base tag 編號落後一版 | 整合者於 `feat/stage1-mvp` 更新 `docs/plan/stage1-mvp-plan.md` 正式授權 P4 範圍 `backend/cmd/server/`（含 `main.go` 與 `main_test.go`）、P5 補充 `.dockerignore`，並同步 base tag 編號（`v5`/`v6`）；由 P4 依草案 4.3 `git merge origin/feat/stage1-mvp` 同步後重審 |
| 2026-12-23 | 整合者／審查者 | 4.4 / 6 | `readme-update-p1` R1 繪圖暫存腳本曾置於 `/tmp/render-readme-diagrams.mjs`（執行後已刪除），與本環境暫存檔放於對話 scratch 目錄之規範不符（`review-p1-r1.md` 試跑觀察） | 記錄本次流程偏差，R2 改將繪圖暫存腳本置於對話 `scratch/` 目錄並於執行後刪除，避免使用 `/tmp` |
