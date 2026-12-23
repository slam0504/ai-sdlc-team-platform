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
