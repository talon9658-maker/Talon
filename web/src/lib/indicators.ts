export interface IndicatorBar {
  time: number
  label: string
  observed?: number
  openClose: [number, number] | null
  high?: number
  low?: number
  volume?: number | null
  mean?: number | null
  ema20?: number | null
  ema50?: number | null
  ema200?: number | null
  upper?: number | null
  lower?: number | null
  rsi14?: number | null
  macdHist?: number | null
  atr14?: number | null
  volumeMean20?: number | null
  vwap?: number | null
}

class Average {
  private values: number[] = []
  private current: number | null = null

  constructor(private readonly period: number) {}

  push(value: number) {
    if (this.current == null) {
      this.values.push(value)
      if (this.values.length === this.period) {
        this.current = this.values.reduce((sum, entry) => sum + entry, 0) / this.period
      }
      return this.current
    }
    this.current += 2 / (this.period + 1) * (value - this.current)
    return this.current
  }
}

export function calculateIndicators(source: IndicatorBar[]) {
  const rows: IndicatorBar[] = []
  let closes: number[] = []
  let volumes: number[] = []
  let gains: number[] = []
  let losses: number[] = []
  let averageGain: number | null = null
  let averageLoss: number | null = null
  let averageTrueRange: number | null = null
  let trueRanges: number[] = []
  let previousClose: number | null = null
  let previousMACD: number | null = null
  let signalValues: number[] = []
  let macdSignal: number | null = null
  let vwapDay = -1
  let vwapVolume = 0
  let vwapValue = 0
  let ema12 = new Average(12)
  let ema20 = new Average(20)
  let ema26 = new Average(26)
  let ema50 = new Average(50)
  let ema200 = new Average(200)
  for (const sourceRow of source) {
    if (!sourceRow.openClose || sourceRow.high == null || sourceRow.low == null) {
      closes = []
      volumes = []
      gains = []
      losses = []
      averageGain = null
      averageLoss = null
      averageTrueRange = null
      trueRanges = []
      previousClose = null
      previousMACD = null
      signalValues = []
      macdSignal = null
      vwapDay = -1
      vwapVolume = 0
      vwapValue = 0
      ema12 = new Average(12)
      ema20 = new Average(20)
      ema26 = new Average(26)
      ema50 = new Average(50)
      ema200 = new Average(200)
      rows.push(sourceRow)
      continue
    }
    const close = sourceRow.openClose[1]
    closes.push(close)
    if (closes.length > 20) closes.shift()
    const mean = closes.length === 20 ? closes.reduce((sum, value) => sum + value, 0) / 20 : null
    const deviation = mean == null ? null : Math.sqrt(closes.reduce((sum, value) => sum + (value - mean) ** 2, 0) / 20)
    const change = previousClose == null ? null : close - previousClose
    if (change != null) {
      gains.push(Math.max(0, change))
      losses.push(Math.max(0, -change))
      if (gains.length > 14) gains.shift()
      if (losses.length > 14) losses.shift()
      if (gains.length === 14 && averageGain == null && averageLoss == null) {
        averageGain = gains.reduce((sum, value) => sum + value, 0) / 14
        averageLoss = losses.reduce((sum, value) => sum + value, 0) / 14
      } else if (averageGain != null && averageLoss != null) {
        averageGain = (averageGain * 13 + gains.at(-1)!) / 14
        averageLoss = (averageLoss * 13 + losses.at(-1)!) / 14
      }
    }
    const trueRange = previousClose == null ? sourceRow.high - sourceRow.low
      : Math.max(sourceRow.high - sourceRow.low, Math.abs(sourceRow.high - previousClose), Math.abs(sourceRow.low - previousClose))
    trueRanges.push(trueRange)
    if (trueRanges.length > 14) trueRanges.shift()
    if (trueRanges.length === 14 && averageTrueRange == null) averageTrueRange = trueRanges.reduce((sum, value) => sum + value, 0) / 14
    else if (averageTrueRange != null) averageTrueRange = (averageTrueRange * 13 + trueRange) / 14
    const shortEMA = ema12.push(close)
    const longEMA = ema26.push(close)
    const macd = shortEMA == null || longEMA == null ? null : shortEMA - longEMA
    if (macd != null) {
      signalValues.push(macd)
      if (signalValues.length > 9) signalValues.shift()
      if (signalValues.length === 9 && macdSignal == null) macdSignal = signalValues.reduce((sum, value) => sum + value, 0) / 9
      else if (macdSignal != null) macdSignal += 2 / 10 * (macd - macdSignal)
      previousMACD = macdSignal == null ? null : macd - macdSignal
    }
    const day = Math.floor(sourceRow.time / 86_400_000)
    if (day !== vwapDay) {
      vwapDay = day
      vwapVolume = 0
      vwapValue = 0
    }
    if (sourceRow.volume != null && sourceRow.volume > 0) {
      const typical = (sourceRow.high + sourceRow.low + close) / 3
      vwapValue += typical * sourceRow.volume
      vwapVolume += sourceRow.volume
    }
    const volume = sourceRow.volume ?? null
    if (volume != null) {
      volumes.push(volume)
      if (volumes.length > 20) volumes.shift()
    } else {
      volumes = []
    }
    const rsi = averageGain == null || averageLoss == null ? null
      : averageGain === 0 && averageLoss === 0 ? 50 : averageLoss === 0 ? 100 : 100 - 100 / (1 + averageGain / averageLoss)
    rows.push({
      ...sourceRow,
      mean,
      ema20: ema20.push(close),
      ema50: ema50.push(close),
      ema200: ema200.push(close),
      upper: mean == null || deviation == null ? null : mean + deviation * 2,
      lower: mean == null || deviation == null ? null : mean - deviation * 2,
      rsi14: rsi,
      macdHist: previousMACD,
      atr14: averageTrueRange,
      volumeMean20: volumes.length === 20 ? volumes.reduce((sum, value) => sum + value, 0) / 20 : null,
      vwap: vwapVolume > 0 ? vwapValue / vwapVolume : null,
    })
    previousClose = close
  }
  return rows
}
