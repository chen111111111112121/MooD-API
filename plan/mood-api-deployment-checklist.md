# MooD API 内部部署配置清单

本清单用于在不修改核心转发、计费和数据库结构的前提下，将现有系统配置为 MooD API 公司内部版本。

## 1. 品牌设置

进入“系统设置 → 站点设置 → 系统信息”：

- 系统名称：`MooD API`
- Logo URL：`/mood-api-logo.png`
- 关于内容：注明 `MooD API，基于 new-api 构建`
- 页脚：保留 new-api、QuantumNous、许可证及源码归属信息

仓库内的 `/mood-api-logo.png` 是用户提供的透明 PNG 原图，可同时用于浅色和深色界面。

MooD 奶油琥珀主题已经设为 default 前端的新用户默认主题；用户仍可在主题设置中选择其他现有主题。

## 2. 注册设置

进入“系统设置 → 认证设置 → 基础认证”：

- 允许注册：开启
- 密码注册：开启
- 邮箱验证：开启
- 邮箱域名限制：开启
- 邮箱别名限制：开启
- 邮箱域名白名单：填写公司的真实邮箱域名

域名白名单只填写域名，不包含 `@`。例如公司邮箱为 `name@example.com`，则填写：

```text
example.com
```

如果存在多个公司域名，使用系统界面支持的逗号分隔格式填写。

## 3. 新用户额度

进入计费或额度相关设置：

- 新用户初始额度 `QuotaForNewUser`：`0`
- 邀请人奖励 `QuotaForInviter`：`0`
- 被邀请人奖励 `QuotaForInvitee`：`0`
- 签到功能：关闭
- 外部充值链接 `TopUpLink`：留空
- 第三方支付配置：全部留空或关闭
- 支付合规确认：不要启用

管理员通过“用户管理 → 编辑用户 → 调整额度”给员工分配或回收额度。

## 4. 公开导航

进入“系统设置 → 站点设置 → 导航模块”，配置 `HeaderNavModules`：

```json
{
  "home": false,
  "console": true,
  "pricing": {
    "enabled": false,
    "requireAuth": true
  },
  "rankings": {
    "enabled": false,
    "requireAuth": true
  },
  "docs": true,
  "about": true
}
```

保留 About 入口，用于展示原项目归属和内部部署说明。

## 5. 员工与管理员侧边栏

进入“系统设置 → 站点设置 → 侧边栏模块”，配置 `SidebarModulesAdmin`：

```json
{
  "chat": {
    "enabled": true,
    "playground": true,
    "chat": true
  },
  "console": {
    "enabled": true,
    "detail": true,
    "token": true,
    "log": true,
    "midjourney": false,
    "task": false
  },
  "personal": {
    "enabled": true,
    "topup": false,
    "personal": true
  },
  "admin": {
    "enabled": true,
    "channel": true,
    "models": true,
    "redemption": false,
    "user": true,
    "setting": true,
    "subscription": false
  }
}
```

该配置会隐藏员工钱包充值、兑换码和订阅入口，同时保留管理员通过用户管理调整额度的能力。

## 6. 部门策略组

第一阶段使用现有用户分组表示部门策略组：

1. 为每个部门创建一个分组标识，例如 `engineering`、`product`、`operations`。
2. 所有部门分组倍率设置为 `1`。
3. 按部门配置可用模型和渠道范围。
4. 在用户管理中将员工分配到对应部门策略组。
5. 不为普通员工开放跨组选择，除非确有业务需要。

注意：这里的部门策略组同时参与渠道路由和计费策略，不等同于完整的组织架构。

## 7. 管理员与渠道安全

- Root 管理员启用 2FA。
- 厂商渠道和 API Key 仅由 Root 管理员维护。
- 普通管理员不共享 Root 账号。
- 不把厂商 API Key 写入 Git、前端环境变量或部署文档。
- 按需启用模型请求限流。
- 生产环境关闭调试日志。

## 8. 部署建议

- 应用：单实例起步
- 数据库：PostgreSQL
- 缓存：Redis
- 入口：Nginx 或 Caddy HTTPS 反向代理
- 编排：Docker Compose
- 建议资源：4 核 CPU、8 GB 内存、可靠 SSD
- 数据库备份：每日一次，保留 7 至 30 天

当前即使只在内网使用，也应配置 HTTPS、管理员 2FA、登录限流和自动备份，为未来公网访问保留安全基础。

## 9. 上线验证

- 公司邮箱能够注册并收到验证码。
- 非公司邮箱无法完成注册。
- 邮箱 `+alias` 无法绕过域名策略。
- 新注册用户额度为 `0`。
- 管理员可以分配和回收额度。
- 普通员工只能看到调试、模型、Token、日志、额度概览和个人设置。
- 员工端不显示真实支付、邀请、签到、订阅、排行榜和公开定价入口。
- 部门策略组能够限制可用模型。
- 普通用户无法查看渠道密钥。
- About、NOTICE、许可证和源码归属保持完整。
