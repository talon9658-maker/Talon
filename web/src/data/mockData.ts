// The trend points trace the demo artwork. They are not historical quotes.
export const assets = [
  {
    id: "btc", name: "Bitcoin", symbol: "BTCUSDT", logo: "/logos/bitcoin-com.png",
    price: "$67,248.30", change: "+2.41%", rising: true,
    trend: [
      78, 80, 81, 81, 81, 81, 83, 86, 92, 98, 103, 105, 106, 105, 103, 99,
      95, 92, 92, 95, 100, 106, 113, 120, 127, 131, 132, 131, 130, 129, 129, 132,
      138, 145, 149, 151, 150, 148, 144, 138, 132, 128, 127, 130, 135, 142, 149, 157,
      163, 167, 168, 167, 166, 165, 166, 168, 175, 181, 184, 183, 182, 180, 179, 180,
      184, 188, 189, 188, 185, 183, 182, 184, 189, 194, 197, 197, 196, 195, 196, 200,
      207, 214, 217, 217, 215, 213, 212, 212, 217, 222, 225, 226, 226, 226, 227, 230,
      235,
    ],
  },
  {
    id: "eth", name: "Ethereum", symbol: "ETHUSDT", logo: "/logos/ethereum-org.png",
    price: "$3,482.16", change: "+1.08%", rising: true,
    trend: [
      104, 107, 108, 108, 108, 108, 110, 114, 120, 126, 128, 127, 126, 124, 125, 128,
      135, 143, 147, 149, 148, 145, 141, 136, 130, 127, 127, 131, 136, 141, 146, 149,
      149, 149, 150, 154, 158, 161, 163, 163, 160, 157, 156, 158, 162, 167, 173, 181,
      188, 193, 195, 194, 192, 190, 189, 191, 196, 201, 203, 203, 201, 199, 198, 200,
      204, 208, 210, 209, 207, 205, 205, 208, 214, 220, 222, 222, 220, 218, 219, 222,
      229, 236, 239, 239, 237, 235, 234, 237, 245,
    ],
  },
  {
    id: "sol", name: "Solana", symbol: "SOLUSDT", logo: "/logos/solana-com.png",
    price: "$183.72", change: "−0.86%", rising: false,
    trend: [
      197, 195, 195, 196, 197, 197, 196, 192, 186, 180, 178, 179, 181, 182, 182, 178,
      170, 162, 159, 160, 162, 165, 166, 165, 159, 153, 151, 152, 154, 155, 156, 154,
      148, 142, 140, 141, 143, 145, 145, 142, 135, 128, 125, 126, 129, 132, 133, 131,
      125, 119, 117, 117, 120, 122, 122, 119, 112, 105, 103, 104, 107, 110, 111, 109,
      101, 93, 91, 92, 95, 98, 98, 95, 85, 76, 73, 74, 77, 80, 82, 79,
      70, 61, 57, 57, 60, 62, 64, 61, 54,
    ],
  },
  {
    id: "bnb", name: "BNB", symbol: "BNBUSDT", logo: "/logos/bnbchain-org.png",
    price: "$592.48", change: "+0.34%", rising: true,
    trend: [
      124, 126, 126, 126, 126, 127, 128, 131, 136, 140, 141, 140, 139, 138, 138, 141,
      149, 156, 160, 160, 158, 156, 155, 156, 161, 166, 168, 167, 165, 163, 162, 164,
      168, 172, 174, 173, 172, 171, 171, 173, 179, 184, 186, 185, 182, 180, 178, 179,
      184, 189, 191, 190, 189, 187, 187, 188, 193, 198, 199, 198, 197, 195, 195, 197,
      203, 209, 210, 208, 206, 203, 201, 202, 208, 214, 216, 216, 214, 212, 212, 214,
      220, 226, 228, 228, 226, 224, 224, 226, 232,
    ],
  },
  {
    id: "xrp", name: "XRP", symbol: "XRPUSDT", logo: null,
    price: "$0.6241", change: "−1.22%", rising: false,
    trend: [
      176, 179, 179, 178, 176, 174, 174, 175, 180, 184, 184, 182, 177, 173, 169, 167,
      168, 169, 168, 166, 163, 160, 158, 159, 163, 166, 166, 162, 157, 151, 146, 143,
      144, 146, 145, 143, 141, 139, 138, 138, 141, 143, 142, 139, 135, 130, 126, 125,
      126, 128, 126, 123, 119, 116, 113, 113, 117, 120, 120, 116, 111, 106, 101, 98,
      98, 99, 97, 95, 91, 89, 87, 87, 90, 93, 92, 89, 85, 80, 76, 73,
      73, 73, 72, 69, 66, 63, 60, 60, 62,
    ],
  },
] as const

export type Asset = (typeof assets)[number]
export type AssetId = Asset["id"]

export const radar = [
  {
    id: "btc", multiple: "1.8×", quality: "数据可用", direction: "偏强", opportunity: 82, risk: 28,
    position: "高于 MA20", flow: "买入占比 68%", interest: "+4.2%", news: "2 条已核验",
  },
  {
    id: "eth", multiple: "1.3×", quality: "数据可用", direction: "偏强", opportunity: 74, risk: 35,
    position: "贴近 MA20", flow: "买入占比 57%", interest: "+2.1%", news: "1 条已核验",
  },
  {
    id: "sol", multiple: "1.6×", quality: "部分覆盖", direction: "承压", opportunity: 41, risk: 79,
    position: "低于 MA20", flow: "卖出占比 63%", interest: "+5.8%", news: "1 条待核验",
  },
  {
    id: "bnb", multiple: "0.9×", quality: "数据可用", direction: "中性", opportunity: 55, risk: 48,
    position: "围绕 MA20", flow: "买卖接近平衡", interest: "+0.6%", news: "暂无匹配",
  },
] as const

export const signals = [
  {
    id: "btc", time: "12:38", title: "成交额放大", priority: "P1",
    detail: "成交额倍数 1.8×，价格同步上行。",
  },
  {
    id: "eth", time: "12:31", title: "持仓变化", priority: "P2",
    detail: "1 小时持仓变化 +3.4%，达到观察阈值。",
  },
] as const

export const initialRules = [
  {
    title: "BTC 成交额放大且价格上行", condition: "成交额倍数 ≥ 1.6 · 价格变化 ≥ 1%",
    note: "最近触发 12:38 · 关联 2 条证据", enabled: true,
  },
  {
    title: "永续持仓快速变化", condition: "持仓变化 ≥ 3% · 观察窗口 1 小时",
    note: "最近触发 12:31 · ETHUSDT", enabled: true,
  },
  {
    title: "新闻与价格方向不一致", condition: "新闻重要度 ≥ 0.7 · 价格方向相反",
    note: "未触发 · 等待完整来源覆盖", enabled: false,
  },
]

export const news = [
  {
    id: "btc", status: "已核验", title: "比特币现货 ETF 资金连续流入",
    meta: "12:36 · Reuters · 关联 BTCUSDT",
    body: "最近一个交易日的现货 ETF 资金继续净流入，市场关注比特币现货需求能否延续。",
    match: "BTCUSDT · 高", impact: "成交额放大 1.8 倍",
  },
  {
    id: "eth", status: "已核验", title: "以太坊网络升级窗口临近",
    meta: "11:58 · CoinDesk · 关联 ETHUSDT",
    body: "升级窗口临近，样例提示可在事件前后观察资金费率与持仓变化。",
    match: "ETHUSDT · 高", impact: "资金费率处于观察区间",
  },
  {
    id: "macro", status: "来源映射", title: "美元指数回落，风险资产短线走强",
    meta: "10:42 · Bloomberg · 宏观主题",
    body: "宏观主题与关注资产存在时间邻近关系，此处作为背景信息展示。",
    match: "宏观主题 · 中", impact: "BTC、ETH 同窗走强",
  },
  {
    id: "sol", status: "待核验", title: "Solana 生态活跃地址周度回升",
    meta: "09:17 · The Block · 关联 SOLUSDT",
    body: "链上活跃度改善与价格表现暂未完全同步，当前样例仍等待来源补充。",
    match: "SOLUSDT · 中", impact: "价格方向尚未确认",
  },
] as const

export const events = [
  { day: "今天", time: "18:00", title: "美国 CPI 公布", detail: "宏观 · 可能影响 BTC、ETH 波动", status: "高关注" },
  { day: "今天", time: "23:30", title: "ETH 网络升级窗口", detail: "网络事件 · 关注 ETHUSDT 资金费率", status: "已排程" },
  { day: "明天", time: "09:00", title: "Binance 合约资金费率结算", detail: "市场事件 · 观察结算前后持仓变化", status: "已覆盖" },
  { day: "明天", time: "15:00", title: "Solana 生态项目发布", detail: "生态新闻 · 等待来源确认与资产映射", status: "待核验" },
]

export const research = [
  { id: "btc", kind: "机会信号", name: "成交额放大", period: "1 小时", change: "+1.24%", status: "已到期" },
  { id: "sol", kind: "风险信号", name: "波动率升高", period: "4 小时", change: "−0.83%", status: "已到期" },
  { id: "eth", kind: "机会信号", name: "持仓变化", period: "1 小时", change: null, status: "未到期" },
  { id: "bnb", kind: "风险信号", name: "流动性观察", period: "24 小时", change: null, status: "数据不完整" },
]

export const sources = [
  { type: "行情", title: "Binance 现货行情", detail: "最近成功 12:40 · 报价延迟 42 ms", status: "可用" },
  { type: "行情", title: "历史 K 线缓存", detail: "覆盖 1m–4h · 仍有 4 个缺口", status: "部分覆盖" },
  { type: "新闻", title: "公开新闻来源", detail: "最近成功 12:36 · 2 个来源待更新", status: "部分覆盖" },
  { type: "新闻", title: "事件日历", detail: "未来 48 小时 · 静态样例数据", status: "演示数据" },
]
