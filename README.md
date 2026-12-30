# ParkQR

给自己用的停车助手。当前仓库是 **M4 呼叫 + 停车记录 + 计费提醒** 的可运行 MVP：车主生成车内二维码，路人扫码呼叫，车主在 App 里回应，路人页面通过 SSE 实时看到结果；车主可以离线记下停车时间、位置、楼层和照片，联网后同步给家人；费率规则保存在手机上，免费时长结束前用本地通知提醒。呼叫过程中双方都可以申请或共享临时位置，全程不暴露双方手机号，电话兜底默认关闭。

> 规划来源见 [`ParkQR_Plan.md`](./ParkQR_Plan.md)。本版实现 M1 呼叫闭环、M2 停车记录和 M4 计费与提醒；M3 自动化（蓝牙触发、轨迹、自检）只预留入口，多人邀请等留给 M5。

## 已实现

- **车主端**（Expo / React Native）：静默创建设备账号、添加车辆、展示二维码、复制短链、离车留言、开关呼叫、启停/轮换短码、设置电话兜底、查看并回应挪车请求、记录停车（时间/位置/楼层/照片，本机优先、联网同步）、查看历史记录、在请求里共享位置或请求路人共享、注册/关闭 Expo 推送通知、查看恢复码和通知记录；设置页按分组进入子页，记录和请求都采用「列表 → 详情」结构；支持本机费率规则、实时费用估算、免费结束前本地通知、服务端备份状态与手动备份。
- **路人端**（React + Vite H5）：按短码展示部分车牌和留言、选择原因、留言、发起呼叫、查看等待时间、主动催促（冷却 + 次数上限）、实时接收车主回应、共享自己的位置或请求车主共享、满足条件时显示预留电话。
- **服务端**（Go 单进程）：
  - 设备令牌、恢复码只存哈希；车辆按成员关系鉴权。
  - 短码：安全随机、大小写归一化、停用/轮换、公开 URL 统一由 `qrcode` 包生成。
  - 呼叫：请求与通知任务同事务写入；立即通知 → 指数退避 + 抖动重试 → 超时升级给其他成员 → 路人催促；优先通知最近一次 `active` 停车会话的成员。
  - 停车：客户端生成 ID、服务端幂等 upsert，支持离线重放；照片解码后重新编码为 JPEG 存入 SQLite，顺带去掉 EXIF；结束停车幂等并保留最早结束时间；会话保存开始时的费率快照，服务端只存储不计算。
  - 备份：`VACUUM INTO` 定时快照 `data/backups`，按保留份数自动清理；`GET/POST /api/v1/backups` 提供状态和手动备份。
  - 位置共享：请求内每人一条临时位置，默认 15 分钟过期，可随时撤销；关闭请求立即全部失效。
  - 通知：通过 Expo Push（`expo-notifications`）发送到已注册的设备令牌，应用在后台或被划掉后仍能收到；没有令牌或 `PARKQR_NOTIFY_MODE=log` 时写服务端日志，可在车主端「设置 → 通知记录」里看到。
  - 电话兜底：默认关闭，owner 主动授权并加密存储；只有请求仍待回应且达到等待时间才返回号码，回应/关闭/关闭授权后立即失效。
  - SSE 下行 + POST 上行；SQLite WAL；单文件备份。
- **类型**：`openapi.yaml` 是唯一接口来源，`packages/api` 自动生成 TypeScript 类型。

## 目录

```text
parkqr/
  server/                 # Go 单进程
    cmd/parkqr/
    internal/
      identity/ vehicle/ qrcode/ contact/ parking/ notify/ job/ backup/
      platform/           # config, db, migrations, http, crypto
  apps/
    owner/                # Expo React Native 车主端
    visitor/              # React + Vite 路人 H5
  packages/
    api/                  # OpenAPI 生成的类型和 typed client
    geo/                  # WGS-84 / GCJ-02 坐标转换与高德地图链接
    tokens/               # 颜色、字号、间距、圆角
  scripts/
    dev-server.sh         # 加载 .env 并启动 Go 服务
    smoke.py              # 端到端冒烟测试（含 SSE）
    phone_check.py        # 电话兜底到点显示与撤销检查
  openapi.yaml
```

## 快速开始

要求：Go ≥ 1.26、Node ≥ 22、pnpm 11、Python 3（仅冒烟测试需要）。

> 项目位于 WSL 文件系统时，请在 WSL 终端里执行下面所有命令。Windows 侧跨 UNC 路径运行 Go / node_modules 会有文件锁和原生依赖问题。

```bash
pnpm install

# 可选：配置 .env（不配置也能跑，通知会写日志）
cp .env.example .env
# 编辑 .env，至少设置 PARKQR_PUBLIC_BASE_URL

# 终端 1：Go 服务（自动读取 ../.env）
pnpm dev:server

# 终端 2：路人端开发服务器（代理 /api 到 8080）
pnpm dev:visitor

# 终端 3：车主端 Expo
pnpm dev:owner
```

首次打开车主端会创建一个账号，并显示恢复码。添加车辆后即可得到二维码和短链。

### 本机体验完整流程

1. 车主端添加车辆，复制短链。
2. 浏览器打开 `http://localhost:5173/p/<短码>`（开发环境），或构建后打开 `http://localhost:8080/p/<短码>`。
3. 选择原因并呼叫。
4. 车主端「请求」页会自动出现（每 5 秒轮询；服务端同时通过 SSE 把状态推给路人页）。
5. 回应后，路人页无需刷新即可看到。
6. 需要见面时，双方都可以在请求里点「共享位置」或「请求共享」，页面会自动刷新位置；默认 15 分钟过期。
7. 停车时在车主端「停车」页记下位置、楼层和照片，结束后在「记录」页随时回看。

### 停车记录

- 点「记下停车位置」即在本机生成一条记录并尝试定位，之后再填楼层备注或加照片。
- 所有写入先落本机（AsyncStorage），联网后自动同步；同一 ID 重放不会产生重复记录。
- 照片上传前会先在服务端解码并重新编码为 JPEG，去掉 EXIF（含 GPS）；单张上限 8MB、2400 万像素。
- 同一成员对同一辆车重新开始停车时，上一条进行中的记录会自动结束。
- 手机定位按 WGS84（GPS 原始坐标）保存和传输；页面会同时显示高德地图使用的 GCJ-02 坐标和 WGS84 原始坐标，打开高德地图时会自动转换为 GCJ-02。不要把 WGS84 原始坐标直接粘到百度地图（BD-09 又会偏移约 1 公里），这是坐标系不同，不是定位漂移。
- 定位结果会检查精度：车主端拒绝误差超过约 120 米的定位结果，并继续等待更好的结果；路人端浏览器会在约 12 秒内取最准的一次定位，精度仍差于约 120 米时会提示改用手机浏览器或到开阔处重试。电脑/笔记本浏览器通常依赖 Wi‑Fi 或网络定位，即使显示约 150 米精度也可能偏差数百米甚至 1 公里，位置共享请尽量用开启「精确位置」的手机浏览器。

### 计费与提醒

- 在「设置 → 计费与提醒」里添加结构化费率规则：名称、免费时长、计费单位、单价、每 24 小时封顶（可选）、备注。
- 规则只保存在手机；开始停车时把当前默认规则复制进这次记录，之后修改或删除规则不会改变旧记录。服务端只保存并原样返回快照。
- 费用按「免费时长后，每个计费单位向上取整 × 单价」估算，封顶按从停车开始计算的每 24 小时窗口生效。金额以分存储，显示为 `¥6`、`¥6.5` 这类短格式。
- 默认在免费时长结束前 5 分钟发本地通知（可改为 0–120 分钟），并在开始计费时再提醒一次。通知只依赖手机，不上传时间或位置；结束停车会取消未触发的提醒。
- 通知权限被关闭时，App 会提示去系统设置开启；没有费率规则时，停车页只记录信息，不显示费用。

### 数据与备份

- 服务端默认每 24 小时用 SQLite `VACUUM INTO` 生成一份一致性快照到 `data/backups`，保留 7 份；启动时先做一次，之后按间隔执行。
- 「设置 → 数据与备份」可以查看自动备份状态、保留份数、最近快照，并手动创建一份。
- 备份只包含服务端数据；停车轨迹（M3）和尚未同步的本机记录不在其中。

### 手机调试

Expo Go 会自动尝试用开发机的局域网地址访问 `:8080`。如果不行，显式设置：

```bash
EXPO_PUBLIC_API_BASE_URL=http://<your_ip>:8080 pnpm dev:owner
```

并确保手机和电脑在同一网络、电脑防火墙放行 8080。生产环境请使用 HTTPS 和正式域名。

> **远程推送需要开发构建**：从 Expo SDK 53 起，Android 上的 Expo Go 不再支持远程推送（本地计费提醒仍可用）。要在后台或被划掉后收到挪车呼叫，请使用 `eas build -p android --profile development` 或 `npx expo run:android` 构建并安装开发包。

Android 定位一直停在「正在获取位置」时：

- 先确认下拉快捷开关里的「位置信息」已打开；Android 12 及以上选「精确位置」更准。
- 室内或地下车库收不到 GPS，可以在系统设置里打开「Wi-Fi 扫描 / 网络定位」，或者先保存楼层备注和照片，回到地面后再点「更新位置」。
- 车主端单次定位等待 12 秒后会改用持续监听（最多 8 秒）和 1 分钟内、误差不超过 120 米的缓存位置；精度不足会提示到开阔处重试，即使仍失败也不会丢记录，停车时间已经先保存。
- 个别没有 Google 服务的机型可能拿不到定位，请以楼层备注和照片为准。

## 配置

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `PARKQR_ADDR` | `:8080` | 监听地址 |
| `PARKQR_DB_PATH` | `data/parkqr.db` | SQLite 路径（相对 `server/`） |
| `PARKQR_PUBLIC_BASE_URL` | `http://localhost:8080` | 拼接公开短链，必须是外部可访问的 HTTPS 域名（生产） |
| `PARKQR_VISITOR_DIR` | `../apps/visitor/dist` | 构建后的路人端目录（相对 `server/`） |
| `PARKQR_SECRET` | 空 | 加密预留电话的密钥；为空时自动生成并存入数据库 `meta` 表 |
| `PARKQR_NOTIFY_MODE` | `auto` | `auto`（有推送令牌时走 Expo Push，否则写日志）/ `log`（只写日志，不请求 Expo） |
| `PARKQR_EXPO_PUSH_URL` | `https://exp.host/--/api/v2/push/send` | Expo Push 发送地址，可指向自建代理 |
| `PARKQR_EXPO_ACCESS_TOKEN` | 空 | 可选：Expo 开启 Enhanced Security for Push Notifications 后填写 |
| `PARKQR_BACKUP_DIR` | `data/backups` | 数据库快照目录（相对 `server/`） |
| `PARKQR_BACKUP_INTERVAL_HOURS` | `24` | 自动备份间隔小时数；`0` 关闭自动备份 |
| `PARKQR_BACKUP_KEEP` | `7` | 保留的快照份数，多余的按时间清理 |
| `PARKQR_TRUST_PROXY` | `0` | 部署在 Caddy/Nginx 后面时设为 `1`，才会信任 `X-Forwarded-For` |
| `PARKQR_BLOCKED_IPS` | 空 | 逗号分隔的 IP 黑名单 |
| `PARKQR_BLOCKED_CODES` | 空 | 逗号分隔的短码黑名单 |

### 推送通知（Expo Push）

服务端不再依赖第三方推送 App，而是通过 Expo Push API 把呼叫推给 `expo-notifications` 获取的设备令牌，再由 FCM（Android）/ APNs（iOS）投递。通知由系统接收，所以 App 在后台、锁屏或被从最近任务划掉后仍能弹出；点击通知会直接打开对应的挪车请求。

配置步骤：

1. **配置 EAS Project ID**：在 Expo 控制台创建项目并执行 `eas init`，或手动把 Project ID 填到 `apps/owner/app.json` 的 `extra.eas.projectId`；也可以在启动时设置 `EXPO_PUBLIC_EAS_PROJECT_ID`。未配置时 App 会提示无法获取推送令牌。
2. **Android FCM 凭据**：准备 Firebase 项目的 FCM V1 服务账号密钥，在 Expo/EAS 凭据中上传（`eas credentials` → Android → Google Service Account Key for Push Notifications）。同时从 Firebase 控制台下载 `google-services.json`，放到 `apps/owner/google-services.json`；这个文件已被 `.gitignore` 忽略，不会提交到仓库。
3. **向 EAS 云构建注入 `google-services.json`**：云构建读不到本地被忽略的文件，需要把它上传为 EAS 的文件类型环境变量（在 `apps/owner` 目录执行）：

   ```bash
   eas env:set \
     --name GOOGLE_SERVICES_JSON \
     --value ./google-services.json \
     --type file \
     --visibility secret \
     --scope project \
     --environment development \
     --environment preview \
     --environment production
   ```

   `apps/owner/app.config.js` 会读取 `GOOGLE_SERVICES_JSON` 并覆盖 `android.googleServicesFile`；本地未设置该变量时回退到 `./google-services.json`。`apps/owner/eas.json` 中的各构建 profile 已分别绑定 `development` / `preview` / `production` 环境。也可以在 Expo 控制台 Project settings → Environment variables 中手动添加，类型选 File、可见性选 Secret，并挂到三个环境。注意修改或新增 `app.config.js` / `eas.json` 后需要提交才能在云构建中生效。
4. **iOS APNs 凭据**：在 EAS 中配置 Apple 推送密钥与 `bundleIdentifier`（`cn.parkqr.owner`）。
5. **构建开发包或正式包**：Android 上的 Expo Go 不支持远程推送，请用开发构建（`eas build -p android --profile development` 或 `npx expo run:android`）安装后测试。首次云构建会生成新的开发包，之后直接安装新包即可；如果之前在 `app.json` 里配置过 `googleServicesFile`，现在由 `app.config.js` 统一接管。
6. **在 App 内开启**：首次创建账号并记下恢复码后会请求通知权限；也可以进入「设置 → 账号与通知 → 挪车推送通知」查看状态、重新开启或关闭推送。开启后 App 会把 ExpoPushToken 通过 `PUT /api/v1/me/push-token` 注册到服务端；关闭时会调用 `DELETE /api/v1/me/push-token` 移除。
7. **验证**：用路人端发起一次呼叫，服务端应通过 Expo Push 发送；可在「设置 → 通知记录」查看 `expo`/`log` 渠道和发送状态。Expo 返回 `DeviceNotRegistered` 时服务端会自动删除失效令牌。如果 App 提示 `Unable to get Firebase Messaging instance` / `Default FirebaseApp is not initialized`，通常是构建时没有带上 `google-services.json`，请检查 EAS 环境变量 `GOOGLE_SERVICES_JSON` 是否已配置到对应环境并重新构建。

本地开发如果暂时没有推送凭据，把 `PARKQR_NOTIFY_MODE=log` 设上即可完全离线运行，所有呼叫仍会记录到服务端日志和「通知记录」里。服务端不会保存手机号，也不会在推送正文里包含完整车牌或内部用户 ID；推送 `data` 只带 `request_id` 和 `kind`。

### 电话兜底

- 默认关闭；只有车辆 owner 能开启。
- 预留电话使用 AES-GCM 加密存储，接口只返回掩码（如 `****8000`）。
- 路人只有在请求仍 `pending`、owner 当前仍授权、且等待时间达到快照中的阈值时，才能拿到号码。
- 车主回应、关闭请求或关闭授权后，状态接口和 SSE 都会立即不再返回号码。

### 位置共享

- 位置只在请求内可见，每次共享默认 15 分钟（可在 60–3600 秒间调整），双方各自最多一条。
- 路人和车主都可以主动共享，也可以请求对方共享；请求时间会通过状态接口和 SSE 同步。
- 关闭请求时，所有位置共享会立即撤销，之后不能再新增。
- 接口返回给路人的位置只包含双方标识、坐标、精度、备注和时间，不包含内部用户 ID。

## 构建与部署

```bash
pnpm build          # 构建路人端到 apps/visitor/dist
pnpm test:server    # Go 单元/集成测试
pnpm typecheck      # 所有 TS 包
pnpm smoke          # 需先启动服务
```

生产建议：一个 Go 进程 + 前面的 Caddy 负责 HTTPS，静态文件由 Go 直接提供：

```text
https://p.example.cn/p/<code>  -> Go 静态文件 (apps/visitor/dist)
https://p.example.cn/api/...   -> Go API
```

`PARKQR_PUBLIC_BASE_URL=https://p.example.cn`，并把 `PARKQR_VISITOR_DIR` 指向构建产物。服务端已内置 SQLite 定时快照（见「数据与备份」），也可以再对 `data/backups` 做异地备份。

## API

OpenAPI 文档：[`openapi.yaml`](./openapi.yaml)。修改后执行：

```bash
pnpm generate:api
```

主要接口：

- 车主端：`POST /api/v1/devices`、`GET/PATCH /api/v1/me`、`PUT/DELETE /api/v1/me/push-token`、`/api/v1/vehicles`、`/api/v1/vehicles/{id}/qrcodes`、`/api/v1/requests`、`POST /api/v1/requests/{id}/reply|close`。
- 停车：`GET/POST /api/v1/parking/sessions`、`GET/PATCH /api/v1/parking/sessions/{id}`、`POST /api/v1/parking/sessions/{id}/photos`、`GET/DELETE /api/v1/parking/photos/{id}`。
- 备份：`GET /api/v1/backups`（状态与列表）、`POST /api/v1/backups`（立即备份）。
- 位置共享（车主）：`POST/DELETE /api/v1/requests/{id}/location`、`POST /api/v1/requests/{id}/location-request`。
- 路人端：`GET /api/public/v1/codes/{code}`、`POST /api/public/v1/codes/{code}/requests`、`GET /api/public/v1/requests/{id}`、`GET .../events`（SSE）、`POST .../nudge`。
- 位置共享（路人）：`POST/DELETE /api/public/v1/requests/{id}/location`、`POST .../location-request`。

## 取舍与后续

- **没有登录页**：设备持有长期令牌；恢复码已生成并哈希存储，但「换手机找回」接口留到多人里程碑。
- **停车记录不做轨迹**：当前只记录开始/结束、单点位置、楼层和照片；连续轨迹属于 M3，入口已在设置页占位。
- **费率只在手机**：服务端不参与金额计算，只保存会话快照，避免不同设备规则不一致；跨设备修改规则不会影响旧记录。
- **提醒是本地通知**：计费提醒不使用服务端推送计时消息，离线也能收到；卸载 App 或关闭通知权限后不会提醒。
- **呼叫推送依赖 Expo Push**：挪车呼叫通过 Expo Push 发到 FCM/APNs，需要配置 EAS Project ID 与推送凭据；未注册令牌或 `PARKQR_NOTIFY_MODE=log` 时只写服务端日志。Expo 返回 `DeviceNotRegistered` 时会自动清理失效令牌；未做 receipt 轮询，极端情况下仍可能保留一枚暂时失效的令牌直到下次发送。
- **照片存 SQLite**：数量少时最省事，备份仍是单文件；照片很多时再迁到对象存储。
- **没有邀请码/多人加入**：表结构已支持 `vehicle_member`，接口留给 M5。
- **通知重试/升级/催促**：升级阈值为 3 分钟，重试 30s/60s/120s（带抖动），催促冷却 60 秒、最多 3 次；这些都是结构化常量，后续可改为车辆配置。
- **限流在内存中**：单进程够用；重启会清零。
- **车主端用轮询**：路人端使用 SSE；车主端每 5 秒拉取列表和展开中的请求详情，避免再维护长连接。
- **短码 10 位**：字符集排除 `I/L/O/U`，数据库唯一约束兜底碰撞。

## 测试

```bash
# 后端
cd server && go test ./...

# 全仓类型检查
pnpm typecheck

# 端到端（需服务运行）
python3 scripts/smoke.py http://localhost:8080
```

冒烟脚本会创建临时账号和车辆，覆盖：短码归一化、车牌掩码、推送令牌注册与注销、电话兜底授权与快照、创建请求、通知任务、催促、车主回应、SSE 实时推送、位置共享与撤销、关闭请求、关闭后拒绝新位置、停车记录幂等同步、费率快照往返、照片上传与读取、结束停车、备份状态与手动备份、访客令牌校验、电话默认不返回。

电话兜底真正“到点显示号码”的行为需要等 60 秒或改数据库时间；本机可以直接跑（第一个参数是服务端使用的 SQLite 路径）：

```bash
python3 scripts/phone_check.py /tmp/parkqr-e2e.db
```
