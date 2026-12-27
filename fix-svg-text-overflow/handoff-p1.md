# 交接紀錄：fix-svg-text-overflow-p1

- **一句話結論**：通過 — 完成 `WorkspaceMap.tsx` 與 `Mindmap.tsx` 的雙層中文防溢出修正（視覺寬度截斷 helper + SVG `<clipPath>` 裁切與懸停 `<title>`），新增真實瀏覽器回歸測試 `frontend/e2e/svg-cjk-overflow.spec.ts` 並通過 `typecheck`、`build` 與 38/38 Playwright E2E（`207ae07ed880fe1885d91d6e9b1f93a602980072`）。
- **關鍵事實（最多 5 行）**：
  1. 分支 `feat/fix-svg-text-overflow-p1` 頂端 SHA：`207ae07ed880fe1885d91d6e9b1f93a602980072`（base tag `fix-svg-text-overflow-p1-base`：`92c0770a9eea8b70004812c5b352b93468d2cb23`），已推送至 `origin/feat/fix-svg-text-overflow-p1`。
  2. 變更範圍（4 檔）：`frontend/src/stage2/svgText.ts`、`frontend/src/stage2/WorkspaceMap.tsx`、`frontend/src/stage2/Mindmap.tsx`、`frontend/e2e/svg-cjk-overflow.spec.ts`；未修改既有 E2E、樣式檔或後端程式。
  3. 雙層防護：`svgText.ts` 以 `Array.from` 逐 code point 計寬（CJK／全形算 2、半形 ASCII 算 1、零寬修飾符算 0，超出補 `…`），`WorkspaceMap` 標題 28／副標 36 視覺單位並套用 `#s2-ws-card-clip`（寬 `cardW - 10 = 238`），`Mindmap` 標題 21／副標 24 視覺單位、補 `<title>{node.title}</title>` 與 `#s2-mindmap-card-clip`（寬 `162`），同時擴寬 `Mindmap` SVG `viewBox` 右緣（`colOrder.length * colWidth + 24`）並標記三欄標題供位置驗證。
  4. 實測驗證：`cd frontend && npm run typecheck && npm run build && npm run test:e2e` → exit 0，38/38 Playwright Chromium E2E 全數通過，包含 `svg-cjk-overflow.spec.ts` 嚴格量測 `getBoundingClientRect()`、`getComputedTextLength()`、`clipPath` 綁定與三欄標題不重疊不裁切（`test-p1.log`）。
  5. 下一步：整合者可將 `handoff-p1.md` 與 `test-p1.log` 提交至 `workflow-records`，並依 `git-branch-workflow` 4.4 送獨立唯讀審查者審查 `207ae07ed880fe1885d91d6e9b1f93a602980072`。

- **目前狀態**：待審查（分支：`feat/fix-svg-text-overflow-p1`，最新 SHA：`207ae07ed880fe1885d91d6e9b1f93a602980072`）
- **基準起點**：`fix-svg-text-overflow-p1-base`（`92c0770a9eea8b70004812c5b352b93468d2cb23`）
- **相關連結**：驗證日誌 `/Users/eason/playground/project/ai-sdlc-team-platform-records/fix-svg-text-overflow/test-p1.log` ｜ worktree `/Users/eason/playground/project/ai-sdlc-team-platform-p1`

## 1. 變更檔清單（4 檔）
- `frontend/src/stage2/svgText.ts`
- `frontend/src/stage2/WorkspaceMap.tsx`
- `frontend/src/stage2/Mindmap.tsx`
- `frontend/e2e/svg-cjk-overflow.spec.ts`

## 2. 已做的決定
- **視覺寬度截斷（`svgText.ts`）**：`charVisualWidth` 將 CJK／全形符號／Emoji 區段計為 `2` 單位、variation selector／ZWJ 計為 `0` 單位、半形 ASCII 計為 `1` 單位，並保留 `ELLIPSIS_UNITS = 2` 確保截斷後加上 `…` 不超過設定視覺寬度上限；以 `Array.from(text)` 切割避免切斷 surrogate pair。
- **`WorkspaceMap.tsx` 雙層防溢出**：卡片標題上限 `28` 視覺單位、副標上限 `36` 視覺單位；於 `<defs>` 新增 `<clipPath id="s2-ws-card-clip"><rect x="0" y="0" width={cardW - 10} height={cardH} rx={8} /></clipPath>` 並綁定至卡片內 `<text>`，確保在任何系統字型寬度下不超過卡片右框線（`248px`）。
- **`Mindmap.tsx` 雙層防溢出與版面檢查**：卡片標題上限 `21` 視覺單位、副標上限 `24` 視覺單位，於 `<g>` 補上 `<title>{node.title}</title>` 提供完整標題提示；於 `<defs>` 新增 `<clipPath id="s2-mindmap-card-clip"><rect x="0" y="0" width={162} height={56} rx={6} /></clipPath>` 並綁定至卡片內 `<text>`；三欄標題（`新增項目 (New)`、`受影響需重審 (Stale)`、`既有脈絡 (Unchanged)`）於 `colWidth = 196` 與 `viewBox` 寬 `colOrder.length * colWidth + 24 = 612` 下完整落於各自欄寬與可視範圍內且互不重疊。
- **瀏覽器回歸測試（`frontend/e2e/svg-cjk-overflow.spec.ts`）**：以 `startTestEnvironment` 建立含長中文標題與 surrogate pair emoji 的決策節點及 `construction_epc` Plan，於 `s2-workspace-map-svg` 與 `s2-impact-svg` 逐卡檢查 `<clipPath>` 綁定、`textRect.right <= cardRect.right + 0.5`、`x + getComputedTextLength() <= cardWidthAttr`，並驗證三欄標題位置與零 console/page errors。

## 3. 已驗證／未驗證
- **已驗證**：
  - `cd frontend && npm run typecheck && npm run build && npm run test:e2e` → exit 0，38/38 Playwright Chromium E2E 全數通過（受測 SHA：`207ae07ed880fe1885d91d6e9b1f93a602980072`；完整輸出：`/Users/eason/playground/project/ai-sdlc-team-platform-records/fix-svg-text-overflow/test-p1.log`）。
- **未驗證**：
  - 尚待獨立唯讀審查者依 `git-branch-workflow` 4.4 審查 `207ae07ed880fe1885d91d6e9b1f93a602980072`。

## 4. 下一步
1. 整合者提交 `handoff-p1.md` 與 `test-p1.log` 至 `workflow-records`，並執行 `./scripts/invoke-reviewer.sh` 審查 `207ae07ed880fe1885d91d6e9b1f93a602980072`。
2. 審查通過後依 4.5–4.7 執行 squash 合併與整合驗證。
