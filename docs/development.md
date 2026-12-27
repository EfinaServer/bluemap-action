# 開發與發版

[English](en/development.md) · [架構](architecture.md) · [呼叫端範例](../README.md#快速開始)

## 本機建置與測試

請使用 [go.mod](../go.mod) 指定的 Go 1.27.5 或更新版本。唯一的外部 Go 套件是 `github.com/BurntSushi/toml`。備妥工具鏈與相依套件後，下列檢查可離線執行。

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
go build -ldflags "-X main.version=$(git describe --tags --always --dirty)" \
  -o bluemap-action ./cmd/bluemap-action/
./bluemap-action -h
```

[CI](../.github/workflows/ci.yml) 在推送至 `main` 或向 `main` 提出 PR 時執行前三項。測試涵蓋 CLI、設定、備份下載與解壓、版本與地圖檢查、渲染監看、前端、壓縮和語言檔等。新測試放在對應套件的 `*_test.go`，用暫存目錄、測試資料和本機 HTTP 伺服器，避免依賴真實面板。修改 workflow 時也請在儲存庫根目錄執行 `actionlint`，使用 `.github/actionlint.yaml` 的執行器標籤。

### 本機渲染

用獨立的測試目錄，先確認[版本與世界目錄](configuration.md#版本檢查)，並設定 `PTERODACTYL_PANEL_URL` 和 `PTERODACTYL_API_KEY`。實際渲染會連外、清除有標記的世界並執行目錄中的腳本。需要相容的 Java（workflow 預設 Temurin 25），有 `.py` 或 `.sh` 腳本才需要 `python3` 或 `sh`。

```bash
./bluemap-action -dir onlinemap-01
```

`-dir` 預設為 `.`。若要重畫全部地圖，在命令後加 `-force-render`。若只要重畫指定地圖，加 `-force-render -force-maps overworld,nether`。兩個旗標都不寫入 `config.toml`。請先看[重畫限制](../README.md#強制重畫)。

## 建置與部署

[build-map.yml](../.github/workflows/build-map.yml) 先在 `runs-on-cache-hit` 上執行 `check-cache`（上限 5 分鐘）。`lookup-only` 查詢只要取得非空的 `cache-matched-key` 就算命中。一般命中使用 `runs-on-cache-hit`，手動強制重畫優先使用 `runs-on-cache-miss`，未命中也用後者。

`build-map` 最多執行 360 分鐘。啟用部署時先核對站台 ID 與權杖，接著取出呼叫端儲存庫、安裝 Java、解析執行檔 tag，並以同一版的 `checksums.txt` 驗證 Linux amd64 執行檔。要求強制重畫時還會確認旗標。還原快取後才執行 CLI。若啟用部署，會先確認 `web/index.html` 和 `web/settings.json` 存在且非空，最後從 `web/` 執行 Netlify CLI 27 的 `deploy --prod --no-build`。

### 快取鍵與還原規則

建置與[刷新](../.github/workflows/refresh-cache.yml)都使用 `{server-directory}/web/maps`。根目錄 `.` 的 `label` 是儲存庫名稱。其他路徑去掉尾端斜線後，把 `/` 換成 `-`，例如 `servers/east/` 變成 `servers-east`。請避免不同站台產生相同標籤。兩份 workflow 要用完全相同的 `server-directory`，並使用相容的執行器。快取版本也取決於路徑和壓縮工具，還原還受分支範圍限制。

| 用途 | 鍵 |
|---|---|
| 建置 | `bluemap-maps-{label}-{run_id}-{run_attempt}` |
| 刷新 | `bluemap-maps-{label}-refresh-{run_id}-{run_attempt}` |
| 共用還原前綴 | `bluemap-maps-{label}-` |

- 完全命中時沿用原快取，不重存。否則依前綴找最近可用的快取，包含舊格式。重跑時 `run_attempt` 會改變，因此可存成新的鍵。
- 建置探測未命中時可從頭渲染。若探測命中，實際還原卻未命中，建置會失敗。前綴命中或從頭建置後，`actions/cache` 只在作業成功時嘗試儲存，部署失敗也不會儲存。
- 刷新作業上限 30 分鐘。還原不到或沒有地圖檔時只警告，不建立空快取。刷新仍需足夠的磁碟空間來解壓與重新打包。排程與容量都可能影響[快取保留](../README.md#刷新快取)。

## 發版、測試與退回

**只有手動執行 [Release](../.github/workflows/release.yml) 才會發版。** 不要先推送 tag，workflow 會拒絕已存在的 tag。`@main` 的呼叫端會直接取得 workflow 變更，`bluemap-action-version: latest` 則要等到正式發版才會換執行檔。

1. **建立預發版。** 在 GitHub Actions 選 **Release → Run workflow**，選定目標 ref，核對提交。`version` 填尚未使用的 `vMAJOR.MINOR.PATCH` 數字版本，勾選 `prerelease`。若要原地轉正式版，這時就用預定的正式版號。帶 `-rc.1` 等後綴的版本必須勾選 `prerelease`。
2. **核對產物。** workflow 會驗證版本格式與 tag，執行 `go vet ./...` 和 `go test ./...`，以 `-X main.version` 寫入版本，交叉編譯[五個平台](../README.md#本機執行)並產生 SHA-256 清單 `checksums.txt`。最後以該次的 `GITHUB_SHA` 為目標建立 tag 與 GitHub Release，自動產生說明並上傳檔案。確認預發版未成為 `latest`。
3. **指定 tag 測試。** 手動執行 [Test Reusable Workflow](../.github/workflows/test-reusable-workflow.yml)，把 `bluemap-action-version` 從 `latest` 改為剛發佈的完整 tag，保持 `deploy: false`（預設）。它會用 `test/test-onlinemap`、真實面板備份和快取執行，消耗執行器額度。核對版本、地圖載入、前端同步與摘要。**勾選 `deploy` 會傳入 Netlify 權杖並部署到指定的正式站。**
4. **轉正式版。** 測試通過後，在 GitHub Releases 編輯使用正式版號的同一筆發行，取消勾選預發版並確認為最新正式版。若測試的是帶後綴的 tag，另從相同提交用未使用的正式版號執行 Release，取消勾選 `prerelease`，再核對新產物。
5. **需要退回時**，把有問題的發行改回預發版並核對 `latest`，或把呼叫端 `bluemap-action-version` 固定為前一個相容的 tag。退回 `v1.4.0` 時須關閉強制重畫，並確認舊版能處理目前的世界與前端。若問題出在 workflow，另將 `uses` 的 `@main` 改為相容的 ref。退回執行檔不會復原已部署的網站或快取。
