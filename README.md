# AI-Native SDLC Team Collaboration Platform (`ai-sdlc-team-platform`)

跨部門 AI-Native SDLC 團隊協作平台（第一階段本地 Docker MVP）。

- 架構藍圖來源：`../ai-sdlc-team-blueprint`
- 工程設計規範：DDD / Clean Architecture（建構於 `github.com/slam0504/go-ddd-core v0.15.0` 與 `github.com/slam0504/go-ddd-adapters v0.14.0`）、BDD → TDD 自動化驗收（`bdd-acceptance`）與 `git-branch-workflow`。
- 運行方式：本機 Docker Compose 優先（零雲端綁定，可原封部署至企業地端機器）。
