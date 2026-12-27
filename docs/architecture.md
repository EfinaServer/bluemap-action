# 執行架構

[English](en/architecture.md) · [設定](configuration.md) · [開發與發版](development.md)

每次執行 CLI 會處理一個伺服器目錄，產生 `web/`。下載執行檔、還原與儲存地圖快取、選擇執行器和部署正式站由 [GitHub Actions](../.github/workflows/build-map.yml) 負責。`internal/netlify` 只產生網站設定。

## 執行順序

[main.go](../cmd/bluemap-action/main.go) 的 `run` 先檢查旗標、面板環境變數與時區，再用 `internal/config` 載入 TOML。`internal/compat` 在下載前確認 Minecraft 版本未超過 BlueMap CLI 支援的上限。有指定重畫清單時，`internal/mapcheck` 先依檔名核對 ID。

| 步驟 | 主要套件與工作 |
|---|---|
| 1. 下載與解壓 | `pterodactyl` 讀取面板 API 宣告的所有備份分頁，按建立時間取最新的成功備份和簽署網址。`extractor` 清除有標記的舊世界，串流或平行下載，只解出選定的目錄。 |
| 2. 檢查世界 | `worldversion` 讀取各根目錄的 gzip NBT `level.dat`。[checks.go](../cmd/bluemap-action/checks.go) 比對版本、檢查結構。`analyzer` 依舊版維度、分開的世界目錄或 `dimensions/*/*` 統計大小。 |
| 3. 取得 BlueMap | `compat` 解析 jar 名稱與 SHA-256。`bluemap` 檢查本機 jar，必要時重新下載。 |
| 4. 準備前端 | `webapp` 從 jar 同步頁面和資源。`lang` 寫入內嵌語言檔。 |
| 5. 設定靜態網站 | `netlify` 寫入 `web/netlify.toml`，將單頁應用程式的備援路徑指向 `/index.html`，並為 `*.json.gz` 與 `*.prbm.gz` 設定 `Content-Encoding: gzip`。 |
| 6. 執行自訂腳本 | `bluemap.RunScripts` 在伺服器目錄依檔名順序執行 `scripts/` 直屬的 `.py` 與 `.sh`。任一腳本失敗就停止。 |
| 7. 檢查地圖並渲染 | `mapcheck` 重新核對指定的 ID，檢查腳本處理後的地圖來源和檔案儲存的壓縮方式。`bluemap.Render` 在伺服器目錄執行 `java -jar <jar> -v <mc_version> -r`，強制重畫時加 `-f`，有指定 ID 時再加 `-m <ids>`。 |
| 8. 完成網站 | `lang` 再次寫入語言檔，避免首次渲染安裝的檔案蓋掉內建版本。`assets` 檢查輸出設定並改寫壓縮資源路徑。 |
| 9. 統計輸出 | `analyzer` 計算 `web/` 的總大小、檔案數及最大檔案大小。無法統計時會警告。 |

## 資料完整性

- **下載與磁碟。** `auto` 採用 `GET` 探測，讓只簽署 GET 的網址也能使用。依 `206` 回應的 `Content-Range` 判斷是否達 64 MiB 門檻。串流直接把壓縮資料送給解壓器，仍會寫出世界檔案。平行下載會先配置 `.backup-*.tar.gz` 暫存檔，以 `WriteAt` 寫入各段，核對範圍和長度，關閉後重新開啟循序解壓，結束時移除。詳見[下載限制](configuration.md#下載備份)。
- **解壓。** 工具先檢查所有目標目錄的 `.bluemap-action` 標記，避免刪除來路不明的資料。新目錄先寫標記，再以 `os.Root` 限制寫入範圍。讀完 tar 後仍繼續讀到 gzip 結尾以驗證校驗碼。同時記錄整份備份中非空區域檔的位置，供地圖檢查比對。
- **jar 驗證。** 內建表以外的版本會查 GitHub Release。同一 tag 的查詢結果可供版本檢查與下載共用。有 `GH_TOKEN` 時用它查詢。取不到 SHA-256 時會警告並略過摘要驗證。有摘要時，本機檔案不符就重抓，下載內容仍不符則失敗。暫存 jar 完成驗證後才改名。
- **地圖載入。** `mapcheck` 只判讀能確定的 HOCON 或 JSON 欄位。`bluemap/monitor.go` 直接轉送兩個輸出串流，以 `Start updating N maps` 核對數量。偵測到漏載就中止 Java，在支援中斷訊號的平台先留 10 秒讓 BlueMap 收尾。若預檢無法判讀來源，遇到 `No regions found` 時就用 BlueMap 印出的世界與維度比對備份。`tiles.go` 在渲染前後檢查所選地圖的圖磚，也在部分重畫前確認未選取地圖有可沿用的輸出。詳見[地圖檢查](configuration.md#地圖檢查)。
- **壓縮。** `webapp/webfiles` 提供前端與壓縮步驟共用的檔案操作。`assets` 檢查 `web/settings.json`，再從 `index.html` 找出唯一的入口 JS。將 `.prbm` 和 `textures.json` 改為 `.prbm.gz` 和 `textures.json.gz`，不重複加副檔名。找不到任一種參照會失敗。

## 診斷與摘要

`internal/notice` 在本機將警告和錯誤寫入標準錯誤輸出。`GITHUB_ACTIONS=true` 時則透過標準輸出建立 Actions 註解。CLI 結束時會印出總數。

Java 執行失敗時，錯誤訊息會附上 JVM 啟動錯誤或 BlueMap 最後的警告和錯誤，最多 64 KiB。只有成功執行後仍無法辨識地圖載入數時，工具才會發出格式警告。

不論 CLI 成功或失敗，只要 `GITHUB_STEP_SUMMARY` 指向可寫入的檔案，[summary.go](../cmd/bluemap-action/summary.go) 就會附加 Markdown 摘要，先列錯誤和警告，再列已取得的伺服器設定、備份、下載時間、重畫選項、渲染時間、各世界大小與網站統計。`CI=true` 但沒有指定路徑時只會警告。渲染時間採 `Asia/Taipei`。

## 執行環境

建置需要 Go 1.27.5 以上。執行時需要相容的 Java、台北時區資料，以及連往面板、備份主機、GitHub 和 Minecraft 資源下載站的網路。`.py` 透過 `python3` 執行，`.sh` 透過 `sh` 執行。只加入可信任的腳本，腳本能改寫世界與設定。詳見[環境變更](configuration.md#升級時的行為變更)。

執行檔版本依序取自建置時的 `-X main.version`、`debug.ReadBuildInfo()` 的 Git revision 前七碼，最後才用 `dev`。
