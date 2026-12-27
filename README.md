# bluemap-action

[English](README.en.md) · [設定參考](docs/configuration.md) · [升級時的行為變更](docs/configuration.md#升級時的行為變更)

用 [BlueMap](https://bluemap.bluecolored.de/) CLI 將 [Pterodactyl](https://pterodactyl.io/) 上最新的成功備份渲染成 Minecraft 3D 地圖。可在本機產生靜態網站，也可透過 GitHub Actions 定期更新並部署到 [Netlify](https://www.netlify.com/)。

## 快速開始

### 1. 準備伺服器目錄

在呼叫端儲存庫建立 `onlinemap-01/`。可複製[範例的 config 目錄](test/test-onlinemap/config)，先閱讀 `core.conf` 中的下載條款，再依備份調整各張圖的 `world` 和 `dimension`。建議只提交設定與自訂檔案，將 `web/` 加入 `.gitignore`。已有 `web/` 時請參考[遷移步驟](docs/configuration.md#從已提交的-web-目錄遷移)。

```text
onlinemap-01/
├── config.toml
└── config/
    ├── core.conf
    ├── webapp.conf
    ├── maps/
    │   ├── overworld.conf
    │   ├── nether.conf
    │   └── end.conf
    └── storages/
        └── file.conf
```

把以下五個必填欄位寫入 `onlinemap-01/config.toml`，換成自己的伺服器識別碼、[世界結構](docs/configuration.md#世界結構)與版本。**每次升級伺服器都要更新 `mc_version`，並確認 `bluemap_version` 支援新版本**，避免舊版 BlueMap 刪除圖磚後仍回報成功。

```toml
server_id = "8e22b0c9"
server_type = "unified"
world_name = "world"
mc_version = "26.4.1"
bluemap_version = "5.31"
```

### 2. 設定 GitHub Secrets

在呼叫端儲存庫的 **Settings → Secrets and variables → Actions** 新增下列機密。

| 名稱 | 用途 |
|---|---|
| `PTERODACTYL_PANEL_URL` | 必填。面板網址，例如 `https://panel.example.com`。 |
| `PTERODACTYL_API_KEY` | 必填。能讀取並下載備份的 Client API 金鑰。 |
| `NETLIFY_AUTH_TOKEN` | 部署時必填，另需在 workflow 填入 `netlify-site-id`。 |

### 3. 建立呼叫端 workflow

將下列內容存成 `.github/workflows/build-map.yml`。範例每天 00:00 UTC 執行，也可手動執行。**第一次測試先保持 `deploy-to-netlify: false`**。確認摘要後，填入站台 ID 並改為 `true`，之後每次成功建置都會部署至正式站。

```yaml
name: Build Map

on:
  schedule:
    - cron: "0 0 * * *"
  workflow_dispatch:
    inputs:
      force-render:
        description: Force a redraw
        type: boolean
        default: false
      force-maps:
        description: Comma-separated map IDs (blank for all)
        type: string
        default: ""

permissions:
  contents: read

jobs:
  build:
    uses: EfinaServer/bluemap-action/.github/workflows/build-map.yml@main
    with:
      server-directory: onlinemap-01
      bluemap-action-version: latest
      java-version: "25"
      runs-on-cache-hit: blacksmith-2vcpu-ubuntu-2404
      runs-on-cache-miss: blacksmith-8vcpu-ubuntu-2404
      force-render: ${{ github.event_name == 'workflow_dispatch' && inputs.force-render == true }}
      force-maps: ${{ github.event_name == 'workflow_dispatch' && inputs.force-maps || '' }}
      deploy-to-netlify: false
      netlify-site-id: your-netlify-site-id
    secrets:
      PTERODACTYL_PANEL_URL: ${{ secrets.PTERODACTYL_PANEL_URL }}
      PTERODACTYL_API_KEY: ${{ secrets.PTERODACTYL_API_KEY }}
      NETLIFY_AUTH_TOKEN: ${{ secrets.NETLIFY_AUTH_TOKEN }}
```

若設定就在儲存庫根目錄，省略 `server-directory`。多台伺服器可複製 `build` 作業，分別更換作業名稱、目錄與站台 ID。沒有 Blacksmith 執行器時，請把兩個 `runs-on-*` 都改成可用的 Linux x64 標籤，例如 `ubuntu-latest`。

## 強制重畫

在 **Actions → Build Map → Run workflow** 勾選 `force-render`。留空 `force-maps` 會重畫所有可更新的地圖，填入 `overworld,nether` 則只重畫這兩張。先確認版本與地圖路徑正確。一般增量更新無法補回未變動區塊遺失的圖磚。

- 請選用支援 `-force-render` 的執行檔。指定地圖時還需支援 `-force-maps`。`v1.4.0` 不支援重畫。workflow 會在下載備份前檢查 `-h`，必要時請用 `bluemap-action-version` 指定已支援的 release tag。
- 地圖 ID 取自 `config/maps/` 的 `.conf` 或 `.json` 檔名，去掉副檔名後，英數字（ASCII）和底線以外的字元會換成底線。指定的 ID 在下載前和腳本執行後都必須存在。只填 `force-maps` 會警告並忽略。
- 只有 `workflow_dispatch` 可啟用重畫。排程不會生效，CLI 也會拒絕 `GITHUB_EVENT_NAME=schedule` 的重畫要求。強制重畫一律使用大型執行器，仍會還原可用快取。
- BlueMap 預設會略過缺少光照資料的區塊。強制重畫不會補出光照資料。
- 未選取的地圖會沿用現有圖磚。若有資料可畫卻沒有本機圖磚，建置會在啟動 Java 前停止。請先執行一般建置，或把缺圖的地圖一起選入。
- 同一儲存庫內，建置和刷新快取共用 `bluemap-maps-{server-directory}` 並行群組。執行中的作業不會被取消，但同一站只保留一個排隊中的執行。後來的排程或刷新可能取代仍在排隊的手動重畫。請確認該次執行有啟動。

## 建置參數

[build-map.yml](.github/workflows/build-map.yml) 的所有輸入都可省略，唯有啟用部署時必須提供站台 ID。`@main` 決定 workflow 版本，執行檔另從 GitHub Releases 下載，兩者更新時間可能不同。

| 輸入 | 預設值 | 說明 |
|---|---|---|
| `server-directory` | `.` | 儲存庫內的伺服器相對路徑。 |
| `bluemap-action-version` | `latest` | 最新正式版或指定的 release tag。 |
| `java-version` | `"25"` | 執行 BlueMap 的 Temurin JDK。 |
| `runs-on-cache-hit` | `blacksmith-2vcpu-ubuntu-2404` | 快取查詢、一般建置有快取時使用。 |
| `runs-on-cache-miss` | `blacksmith-8vcpu-ubuntu-2404` | 無快取或強制重畫時使用。 |
| `force-render` | `false` | 手動強制重畫。 |
| `force-maps` | `""` | 重畫的地圖 ID，以逗號分隔。 |
| `deploy-to-netlify` | **`true`** | 部署前會確認 `web/index.html` 和 `web/settings.json` 存在且非空，再以 Netlify CLI 27 部署到正式站。 |
| `netlify-site-id` | 無 | 部署時必填。 |

## 快取與執行器

`check-cache` 只查詢 `web/maps` 快取。一般建置只要查到完全相符或前綴相符的快取，就會用 `runs-on-cache-hit`。若查到卻無法還原，建置會停止。沒有命中時用 `runs-on-cache-miss`。建置作業成功且未完全命中時才會嘗試另存快取，關閉部署也會存。

大型地圖請先看建置前後紀錄中的 `df -h` 和 `free -h`。估算磁碟空間時，加總快取解開後的 `web/`、平行下載的備份壓縮檔和解壓後的世界，另預留打包快取時壓縮檔的空間。磁碟或記憶體不夠就把 `runs-on-cache-hit` 改成較大的機器，例如 `blacksmith-8vcpu-ubuntu-2404`。

### 刷新快取

若建置間隔接近或超過七天，可另建以下 workflow 降低快取過期的機會。兩份 workflow 的 `server-directory` **寫法必須完全相同**，包含開頭的 `./` 和結尾斜線，才能共用並行群組與快取路徑。

```yaml
name: Refresh Maps Cache

on:
  schedule:
    - cron: "0 0 */5 * *"
  workflow_dispatch:

permissions: {}

jobs:
  refresh:
    uses: EfinaServer/bluemap-action/.github/workflows/refresh-cache.yml@main
    with:
      server-directory: onlinemap-01
      runs-on: blacksmith-2vcpu-ubuntu-2404
```

[refresh-cache.yml](.github/workflows/refresh-cache.yml) 不需要機密或 Java。`server-directory` 預設為 `.`，`runs-on` 預設如上。只有還原的快取含有地圖檔，且鍵與本次不同時，才會另存。排程按每月日期從 1 日起每五天執行，跨月間隔可能縮短。排程延遲或容量淘汰仍可能使快取失效。詳見[快取鍵與還原規則](docs/development.md#快取鍵與還原規則)。

## 本機執行

安裝與所選 BlueMap 相容的 Java。若 `scripts/` 內有 `.py` 或 `.sh`，還需要 `python3` 或 `sh`。以下 Linux x64 範例使用已登入的 GitHub CLI、`sha256sum` 和上述兩個 Pterodactyl 環境變數。請先在環境中設定這兩個變數。

```bash
set -eu
repo=EfinaServer/bluemap-action
bin=bluemap-action-linux-amd64
tag=$(gh release view --repo "$repo" --json tagName --jq .tagName)
gh release download "$tag" --repo "$repo" -p "$bin" -p checksums.txt
awk -v bin="$bin" '$2 == bin' checksums.txt | sha256sum -c -
chmod +x "$bin"
./"$bin" -dir onlinemap-01
```

執行檔會產生 `onlinemap-01/web/`，不會自行部署。發佈平台包含 `linux/amd64`、`linux/arm64`、`darwin/amd64`、`darwin/arm64` 和 `windows/amd64`。

[架構與摘要](docs/architecture.md) · [開發、測試、發版與退回](docs/development.md) · [MIT 授權條款](LICENSE)
