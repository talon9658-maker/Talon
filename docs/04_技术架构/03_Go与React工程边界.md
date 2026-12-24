# Go 后端与 React 前端工程边界

[[01_系统总体架构设计]] · [[07_REST与实时消息协议]] · [shadcn-fintech 前端模板](../../web/README.md)

## 后端模块

建议一个 Go module，`cmd/talon` 只处理参数和退出信号；`internal/app` 负责装配。业务模块按需出现，不创建空壳层。

| 目录（internal 下） | 唯一写入职责 | 对外契约 |
|---|---|---|
| exchange、asset | 外部 DTO 转换、品种和规则版本 | 标准交易标识、交易状态、来源能力 |
| market、orderbook | 行情快照、时间桶、序列和盘口簿 | 不可变观察与缺口事件 |
| monitoring、indicator | 池容量和滚动指标 | 订阅需求、特征、预热和过期状态 |
| capitalflow、concentration、derivatives | 成交分级、分布与合约因子 | 只读特征批次，不访问源 API |
| intelligence、calendar | 文章、事件、证据与预约 | 新闻覆盖和按时点事件视图 |
| anomaly、strategy | 异动和条件树执行 | 决策记录，不直接发消息或查交易所 |
| alert、notification、signal | 告警状态、发送尝试、追踪期限 | 恢复、重试和评价任务 |
| storage、platform、research | 事务与文件、采样、外部任务 | 实现消费方定义的小接口 |

数据适配器依赖领域类型，领域计算只接受输入值、显式时钟和历史状态。命令写入所属模块，跨域查询读快照。按错误类型区分限额、重试、永久不支持、时钟偏差和数据损坏，不用空数组掩盖失败。HTTP、WS、任务均有生命周期上下文，取消时释放连接和计时器。

## 前端模块

`web/src/app/(talon)` 定义工作台路由，`web/src/components/talon` 放领域页面与图表，`web/src/hooks` 管请求、行情和页面状态，`web/src/lib` 放接口客户端和展示计算。策略信号由 Go 评估。

- `useApi` 和 `useAction` 管理查询及操作状态，React Context 共享市场、自选和工作区状态。历史 K 线从本地查询并按需补缺，当前蜡烛可接收实时增量。
- 开发时 Go 的 `-dev-web` 选项将页面请求代理到本机 Next.js 开发服务。生产构建将 Next.js 静态导出到 `web/dist` 并由 Go 内嵌。工作台使用同源 REST 和 WebSocket，上游密钥由后端管理。
- 依赖按实际功能引入并固定锁文件，不同时引入多个状态或图表包装方案。预览样本须打上「示例」标签且不能写正式环境。
