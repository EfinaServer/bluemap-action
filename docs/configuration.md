# 伺服器設定

[English](en/configuration.md) · [快速開始](../README.md) · [升級時的行為變更](#升級時的行為變更)

## config.toml

每台伺服器各用一個目錄。把 `config.toml` 和 BlueMap 的 `config/` 放在同一層。前五項必填，其餘選填。請先填完所有頂層欄位，再寫 `[web]`。

```toml
server_id = "8e22b0c9"
server_type = "unified"
world_name = "world"
mc_version = "26.4.1"
bluemap_version = "5.31"

name = "My Server"
download_mode = "auto"
download_connections = 0
version_check = "strict"
web_sync = "auto"

[web]
title = "{projectName} | Minecraft {minecraftVersion}"
description = "Explore {projectName} in 3D."
```

| 欄位 | 設定方式與預設值 |
|---|---|
| `server_id` | Pterodactyl 面板網址中的伺服器識別碼，只填一段路徑。 |
| `server_type` | 依[世界結構](#世界結構)選 `unified`、`vanilla` 或 `plugin`。 |
| `world_name` | 主世界相對於備份根目錄的路徑。用 `/` 分隔，結尾的 `/` 會移除。不可含 `.`、`..` 路徑區段、反斜線或控制字元。 |
| `mc_version` | 伺服器的 Minecraft 版本，傳給 BlueMap 的 `-v`。 |
| `bluemap_version` | BlueMap CLI 版本，可帶前綴 `v`。 |
| `name` | 專案名稱，預設為伺服器目錄名稱。 |
| `download_mode` | 預設 `auto`，也可指定 `single` 或 `parallel`。 |
| `download_connections` | 平行下載的連線數。預設 `0` 自動調整，可固定為 1 到 32。 |
| `version_check` | 預設 `strict`，`off` 會把兩道版本檢查的錯誤降為警告。 |
| `web_sync` | 預設 `auto`，`off` 會略過[前端同步](#前端同步)。 |
| `[web]` 的 `title`、`description` | 可分別指定標題與描述。省略時沿用可辨識的舊值，否則用範本預設值。 |

## 環境變數

CLI 需要 `PTERODACTYL_PANEL_URL`（面板網址）與 `PTERODACTYL_API_KEY`（可讀取並下載備份的 Client API 金鑰）。可選填 `GH_TOKEN` 供工具查詢 GitHub Release。請在執行環境設定，避免將金鑰寫進 `config.toml`。使用 Actions 時請依[機密設定](../README.md#2-設定-github-secrets)傳入，workflow 只在執行檔的 `-h` 列出 `-force-render` 時提供 `GH_TOKEN` 給建置程序。`v1.4.0` 或無法辨識的版本仍可在沒有此權杖的情況下執行一般建置。

## 版本檢查

**每次升級伺服器都要同步更新 `mc_version`，並確認 `bluemap_version` 支援該版。** 例如 Minecraft 26.4 至少需要 BlueMap 5.30，26.4.1 至少需要 5.31。舊版 BlueMap 讀取較新的世界時，可能刪掉圖磚卻回報成功。之後的增量渲染會略過未變動的區塊，無法補回這些圖磚。先修正版本，再[手動強制重畫](../README.md#強制重畫)。

1. **下載備份前**，工具會核對 BlueMap CLI 支援的 Minecraft 版本上限。超過上限或無法確認相容性就停止。內建表涵蓋 5.0 到 5.31。早於 5.0 的版本採用 1.20.6 作為上限。
2. **解壓後**，工具讀取每個解出的世界根目錄下的 `level.dat`。任何一個世界比 `mc_version` 新就停止，較舊只警告。主世界的檔案缺漏、損壞或版本無法比較也會停止。次要世界無法驗證時只警告。工具不逐一檢查區塊版本。

如果 BlueMap 比內建表最新版本還新，且 `mc_version` 未超過表內最新上限（26.4.1），第一道檢查會直接通過。超過時會查詢該 tag 的 GitHub Release，讀取 CLI 支援範圍。若不支援、格式無法辨識、連線失敗或遭限流，`strict` 都會停止。表外版本在取得 jar 檔名與 SHA-256 時也會用到 GitHub API。

遇到無法判讀的版本，先更新 bluemap-action 或稍後再試。只有自行確認相容性後才暫時設 `version_check = "off"`。每次都會警告，仍可能刪掉圖磚並將結果部署或存入快取。此設定不會略過設定格式、檔案完整性或地圖檢查。

## 世界結構

先在備份中找 `level.dat` 與實際有資料的 `region/r.*.mca`，再選 `server_type`。下表是預設放法。模組、衍生版、自訂世界目錄或未完成的搬移都可能改變路徑。**Spigot 從 26.1 到 26.4.1 仍選 `plugin`**。

| 伺服器 | 26.1 以前（如 1.21.11） | 26.1 系列起 |
|---|---|---|
| 原版 | `vanilla` | `unified`（從 26.1 Snapshot 6 起） |
| Fabric、Forge、NeoForge | `vanilla` | `unified` |
| CraftBukkit、Spigot | `plugin` | **`plugin`** |
| Paper | `plugin` | `unified`（26.1.1 起的公開版本） |
| Purpur、Folia | `plugin` | `unified`（26.1.2 起的公開版本） |

以下假設 `world_name = "world"`。把範例中的 `world` 和 `dimension` 寫入各自的 `config/maps/*.conf`。`world` 指向含 `level.dat` 的世界根目錄，路徑相對於伺服器目錄。維度另用 `dimension` 指定。

### 共用目錄的 unified 和 vanilla

兩者都只解出 `world/`。`unified` 的三個 `region/` 分別位於 `world/dimensions/minecraft/` 下的 `overworld/`、`the_nether/`、`the_end/`。舊版 `vanilla` 則分別在 `world/`、`world/DIM-1/`、`world/DIM1/` 下。兩種結構用相同的三份設定。

```conf
# overworld.conf
world: "world"
dimension: "minecraft:overworld"
render-mask: [
  { min-x: -4000, max-x: 4000, min-z: -4000, max-z: 4000 }
]
```

```conf
# nether.conf
world: "world"
dimension: "minecraft:the_nether"
```

```conf
# end.conf
world: "world"
dimension: "minecraft:the_end"
```

上例的 `render-mask` 可整段刪除以取消範圍限制。BlueMap 5.31 不接受放在最外層的 `min-x`、`max-x`、`min-z`、`max-z`。

### 分開目錄的 plugin

`plugin` 會解出 `world/`、`world_nether/` 和 `world_the_end/`。主世界沿用上面的 `overworld.conf`，另兩張圖改用下列設定。

```conf
# nether.conf
world: "world_nether"
dimension: "minecraft:the_nether"
```

```conf
# end.conf
world: "world_the_end"
dimension: "minecraft:the_end"
```

| 維度 | 舊版的區域檔路徑 | Spigot 26.1 起的區域檔路徑 |
|---|---|---|
| 主世界 | `world/region/` | `world/dimensions/minecraft/overworld/region/` |
| 地獄 | `world_nether/DIM-1/region/` | `world_nether/dimensions/minecraft/the_nether/region/` |
| 終界 | `world_the_end/DIM1/region/` | `world_the_end/dimensions/minecraft/the_end/region/` |

自訂維度 `demo:caves/deep` 對應世界根目錄下的 `dimensions/demo/caves/deep/`。舊版也可能有 `dimensions/`。工具不會自動解出上述世界根目錄以外的其他世界。

## 地圖檢查

**想保留現有圖磚但停止更新某張圖，請移除該圖的 `world` 欄位**。若 `web/maps/<id>/` 內沒有任何本機檔案，工具會警告。展示資料請另做長期備份，快取過期後 BlueMap 無法重建。`world: ""` 會指向工作目錄，因此會讓建置失敗。

工具在自訂腳本執行後檢查 `config/maps/` 下的 `.conf` 和 `.json`。指定重畫清單時，工具也會檢查未選取地圖的既有圖磚。若未選取的地圖沒有圖磚且有資料可畫，請先執行一般建置或將它一併選入，否則建置會失敗。缺圖但無法判讀來源時只警告。未選取地圖的來源設定錯誤不會擋下預檢。CLI 會拒絕多餘參數，例如 `-force-render false`。不需強制重畫時，請省略旗標或寫成 `-force-render=false`。BlueMap 優先使用 `dimensions/<namespace>/<key>/`，即使該目錄是空的。新版目錄不存在時才找舊路徑的 `region/`。

| 結果 | 情況與處理方式 |
|---|---|
| 失敗 | 缺少 `config/maps/`、無法讀取所選地圖的設定檔、地圖 ID 衝突，或指定的 ID 空白、重複或不存在。請核對檔名與重畫清單。 |
| 失敗 | 目標路徑找不到非空區域檔，但備份中同組世界的其他位置有該維度資料，或指定的世界有資料卻未解出。依訊息核對 `server_type`、`world` 與 `dimension`，也要留意空的新目錄遮住舊資料。 |
| 失敗 | 使用早於 5.23 的 BlueMap，世界根目錄存在、維度沒有區域檔，但地圖已有 3D 圖磚。工具會在啟動 Java 前停止，避免刪光 3D 圖磚。若只剩 PNG，預檢只會警告。請升級到 5.23 以上，或移除 `world` 保留舊圖。 |
| 警告 | 同組也找不到該維度資料時，該維度可能尚未有人造訪或已停用。若以相對路徑指定的世界根目錄不存在，BlueMap 會略過該圖。以 `world` 為例，同組包含 `world_nether` 和 `world_the_end`，自訂維度也會查舊 Bukkit 的 `world_<namespace>_<key>`。其他世界如 `creative_nether`、`world_old` 不會單獨造成失敗。 |
| 警告 | 結構與 `server_type` 不符，或同組同一維度有兩份資料。只有主世界資料或新舊格式混用時，建議可能列出多個值。請核對實際使用的存檔。 |
| 警告 | 目錄內沒有地圖檔，或因 `include`、替換、重複鍵等語法無法判讀來源。請檢查 BlueMap 的輸出。 |

渲染開始時，工具會核對 BlueMap 實際載入的地圖數。扣除純展示地圖和已確認相對路徑缺少根目錄且無同組資料的地圖後，若載入數仍不足就中止。不存在的絕對路徑仍計入應載入數。若來源原本無法判讀，BlueMap 回報找不到區域時，工具會用輸出中的世界與維度比對備份。同組其他位置有資料就中止，否則警告該圖未更新。若已有區域檔，請檢查 `render-mask`。

**早於 5.23 的 BlueMap 仍可能刪光來源無法判讀的地圖。** 此時工具會先警告並繼續渲染。所有版本都會在渲染後檢查 `web/maps/<id>/tiles/`。若原有的 3D 圖磚全部消失，或原先只有 PNG 圖磚的地圖失去所有圖磚，建置會失敗。這能阻止部署和儲存快取，無法還原本機檔案。請先備份。若刻意清空地圖，請刪除 `web/maps/<id>` 後重跑。在 Actions 上請改刪地圖快取。

## 下載備份

保留 `download_mode = "auto"` 即可。工具以 `GET` 搭配 `Range: bytes=0-0` 探測。收到 `206 Partial Content`、正確的一個位元組及有效的 `Content-Range: bytes 0-0/N`，且總長度 `N` 至少為 64 MiB 才會平行下載。一般探測失敗、不支援 Range 或檔案較小時改用單線串流。HTTP 401、403、404、取消或逾時仍會停止。總長度取自 `Content-Range`，片段的 `Content-Length` 只代表該次回應大小。

- `parallel` 不受 64 MiB 門檻限制，但探測必須成功且能取得正確的範圍和正總長度。平行下載開始後，任何分段的範圍或長度不符都會失敗。連線數預設為 2，達 256 MiB、1 GiB、4 GiB 時依序改用 4、8、12。
- `single` 略過探測和壓縮檔暫存，仍會把解出的世界寫入磁碟。串流的整份壓縮備份上限為 10 GiB。兩種方式解出的單一檔案上限都是 10 GiB。

## 前端同步

使用[範例設定](../test/test-onlinemap/config)時，請先閱讀 `core.conf` 的下載條款。範例已啟用 `accept-download`，確認同意後才執行。在 `webapp.conf` 保持 `enabled: true`、`webroot: "web"` 和 `update-settings-file: true`。地圖使用 `storage: "file"`，在 `storages/file.conf` 設 `root: "web/maps"` 與 `compression: gzip`。Netlify 前端只支援 gzip。也可寫成 `compression: "bluemap:gzip"`。若本次更新的地圖使用檔案儲存且明確指定其他壓縮方式，工具會在啟動 Java 前停止。設定無法判讀、停用前端或使用其他 `webroot` 時會略過這項檢查。

**目前不支援 `client-decompression`。** 在 `config/webapp.conf` 設 `client-decompression: false`。若渲染後 `web/settings.json` 的 `clientDecompression` 為 `true`，建置會失敗。Netlify 已用 gzip 標頭提供壓縮檔，前端再加副檔名會請求 `.gz.gz`。

預設 `web_sync = "auto"` 會在腳本與渲染前從指定 BlueMap CLI jar 的 `webapp.zip` 更新 `web/`。

| 項目 | 同步時的處理方式 |
|---|---|
| `index.html` | 沒有舊頁面就用新版範本。若舊頁面符合已知原版結構，保留 `title`、`og:title`、`og:site_name`、`description`、`og:description`。未設定下列覆寫值且有無法辨識的修改時會警告並略過整次同步。 |
| `[web]` | 指定 `title` 或 `description` 任一欄就會套用新版範本，其他自訂 HTML 會被取代。標題套用到前三欄，描述套用到後兩欄。兩者都支援 `{projectName}`、`{minecraftVersion}` 並會做 HTML 跳脫。 |
| `assets/` | 以 jar 版本覆寫檔名帶雜湊值的資源。若舊頁面符合原版結構，會清除它引用但新版已移除的原版雜湊檔及對應的 `.map`。不帶雜湊值的檔案只補缺少的，保留現有圖示。 |
| 其他檔案 | 同步步驟不碰 `maps/`、`settings.json`、`lang/`，也不安裝 `sql.php`。BlueMap 和後續步驟仍會更新輸出。 |

`[web]` 的 `title` 只影響初始 HTML 和分享預覽。前端載入後，瀏覽器分頁標題由目前語言檔的 `pageTitle` 決定。

若要自行維護前端，設 `web_sync = "off"`。這只關閉同步，語言檔、`netlify.toml` 與壓縮處理仍會執行。若 `webapp.conf` 明確停用前端或改用其他 `webroot`，工具會略過同步與壓縮處理，workflow 的快取和部署路徑仍固定在 `web/` 下。

### 從已提交的 web 目錄遷移

1. 先備份 `web/`，確認展示用地圖也有可還原的圖磚。把標題與描述搬到 `config.toml` 的 `[web]`，另存其他 HTML 修改。自訂 JavaScript 和 CSS 可改由 `webapp.conf` 的 `scripts` 與 `styles` 載入。
2. 把自訂圖示存到伺服器目錄的 `branding/poi.svg`。提交這個檔案和下列 `scripts/01-icon.sh`，每次建置都會在同步後複製圖示。

```sh
set -eu
mkdir -p web/assets
cp branding/poi.svg web/assets/poi.svg
```

3. 在伺服器目錄的 `.gitignore` 加上 `/web/`，從該目錄執行 `git rm -r --cached -- web/` 停止追蹤，保留本機檔案。確認變更後一併提交。Actions 只快取 `web/maps`，其他自訂檔案也要有可重建的來源。
4. 從乾淨的目錄建置，先設 `deploy-to-netlify: false`。檢查同步紀錄與警告，再用本機輸出或測試站確認圖示、分享預覽、語言選單、圖磚和材質。

### 語言檔

渲染前後都會覆寫 `web/lang/` 下的 `en.conf`、`zh-CN.conf`、`zh-TW.conf`、`zh-HK.conf` 和 `settings.conf`。選單只列這四種語言，預設英文並偵測瀏覽器語言。其他語言檔不會被刪除。語言檔除了兩個網頁佔位符，也支援 `{toolVersion}`（執行檔版本）和 `{renderTime}`（最終為渲染完成的台北時間）。

## 升級時的行為變更

- **先檢查本機世界目錄。** 若看到 `refusing to delete …: missing or invalid .bluemap-action ownership marker`，請先備份並移走舊目錄，再重新執行。工具會在新解出的每個世界根目錄建立空白的 `.bluemap-action` 一般檔案。下次執行會先刪除有此標記的目標目錄，即使這次備份缺少該世界。改用單一根目錄後，有標記的舊 `_nether` 和 `_the_end` 目錄也會清除。切勿替要保留的世界手動補標記。
- **建置會提早停止。** 版本檢查不通過、主世界未解出任何檔案、備份分頁異常、分段或 gzip 驗證失敗、已知的 jar 摘要不符且重新下載仍無效，都會中止。地圖來源或載入失敗、無效的重畫清單、損壞的前端封裝、無法驗證網站設定、入口 JS 或壓縮路徑也會擋下建置。失敗後 workflow 不會部署或儲存這次的地圖快取。
- **檢查設定與腳本。** 未知的 TOML 設定鍵會警告，無效路徑或選項會失敗。新版執行檔會過濾子程序環境，讓自訂腳本與 Java 不再繼承 `PTERODACTYL_*`、`GH_TOKEN`、`GITHUB_TOKEN`、`NETLIFY_AUTH_TOKEN`。`v1.4.0` 沒有這項保護。只執行可信任的腳本。
- **檢查建置環境。** 自行編譯需要 Go 1.27.5 以上。使用已發佈的執行檔不需要 Go。前端預設同步，快取命中時預設改用[小型執行器](../README.md#快取與執行器)。
