import { useState } from 'react';

type Leaf = { indicator: string; market: string; window: string; unit: string; cmp: string; value: string };
type Operator = 'AND' | 'OR' | 'NOT' | 'K_OF_N';
type Group = { op: Operator; children: Node[]; minimum?: number };
type Node = Leaf | Group;
type Tree = { schema: number; scope: string; clock: string; mode: string; confirm_windows: number; instrument_ids?: string[]; root: Node; final?: Node };
export type Signatures = Record<string, { unit: string; windows: string[]; markets: string[] }>;

const scopes: Record<string,string> = { all:'全部市场', spot:'现货', perpetual:'永续', watch:'自选', matched_usdt_spot_perpetual:'现货与永续配对', static:'指定交易对' };
const groups: Record<Operator,string> = { AND:'全部满足', OR:'任一满足', NOT:'取反', K_OF_N:'至少满足 K 项' };
const comparisons: Record<string,string> = { lt:'小于', lte:'小于等于', gt:'大于', gte:'大于等于', eq:'等于', ne:'不等于' };
const names: Record<string,string> = {
  'I01.return':'涨跌幅', 'I02.range':'区间振幅', 'I02.position':'区间位置', 'I09.volume_ratio':'成交额倍数',
  'I17.large_net':'大额成交净额', 'I17.large_positive_buckets':'近三根 5 分钟大额净买入桶数', I26:'持仓量增幅', quote_volume:'自然周期成交额', 'quote_volume.rolling':'滚动 24 小时成交额', 'I02.range_rolling':'滚动 7 天振幅', confirmed_negative_news:'已核验重大负面新闻数',
  'I10.volume_rank':'成交额历史分位', 'I10.volume_q95_met':'达到历史 Q95（1 是、0 否）', 'I10.oi_growth_rank':'持仓增长历史分位', 'I02.prior_range':'前窗口振幅',
  volume_streak:'成交额连续增长桶数', cross_prior_high:'突破前高', 'I17.large_share':'大额成交占比',
  'I30.balance':'主动成交方向差', taker_sell_share:'主动卖出占比', 'I37.official_policy':'官方政策重要度', related_news:'相关新闻数',
};
const markets: Record<string,string> = { spot:'现货', perpetual:'永续', asset:'资产' };

function object(value: unknown): value is Record<string, unknown> { return typeof value === 'object' && value !== null && !Array.isArray(value); }

function validNode(value: unknown, depth = 1): value is Node {
  if (!object(value) || depth > 8) return false;
  if ('op' in value) return typeof value.op === 'string' && Object.hasOwn(groups, value.op) && Array.isArray(value.children) && value.children.length > 0 && value.children.every((child) => validNode(child, depth + 1));
  return ['indicator','market','window','unit','cmp','value'].every((name) => typeof value[name] === 'string');
}

export function parseBuilder(text: string): Tree | undefined {
  try {
    const value: unknown = JSON.parse(text);
    if (!object(value) || value.schema !== 1 || typeof value.scope !== 'string' || !Object.hasOwn(scopes, value.scope) || typeof value.clock !== 'string' ||
      typeof value.mode !== 'string' || typeof value.confirm_windows !== 'number' || !validNode(value.root) ||
      (value.final !== undefined && !validNode(value.final)) || (value.instrument_ids !== undefined && (!Array.isArray(value.instrument_ids) || value.instrument_ids.some((id) => typeof id !== 'string')))) return undefined;
    return value as Tree;
  } catch { return undefined; }
}

export function StrategyBuilder({tree, signatures, onChange, disabled}: {tree:Tree; signatures:Signatures; onChange:(next:Tree)=>void;disabled:boolean}) {
  return <fieldset className="rule-builder" disabled={disabled}>
    <div className="rule-fields">
      <label>策略范围<select value={tree.scope} onChange={(event) => onChange({...tree, scope:event.target.value, instrument_ids:event.target.value === 'static' ? [] : undefined})}>
        {Object.entries(scopes).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
      </select></label>
      <label>评估周期<select value={tree.clock} onChange={(event) => onChange({...tree,clock:event.target.value})}>
        {['1m','5m','15m','1h','4h'].map((step) => <option key={step} value={`close:${step}`}>{step}</option>)}
      </select></label>
      <label>连续确认窗口<input type="number" min={1} max={20} value={tree.confirm_windows} onChange={(event) => onChange({...tree,confirm_windows: Number(event.target.value)})} /></label>
      {tree.scope === 'static' && <StaticInstruments ids={tree.instrument_ids ?? []} onChange={(ids) => onChange({...tree,instrument_ids:ids})} />}
    </div>
    <NodeEditor node={tree.root} signatures={signatures} depth={1} label="主条件" onChange={(root) => onChange({...tree,root})} />
    {tree.final && <NodeEditor node={tree.final} signatures={signatures} depth={1} label="末窗口门槛" onChange={(final) => onChange({...tree,final})} remove={() => onChange({...tree,final:undefined})} />}
  </fieldset>;
}

function StaticInstruments({ids,onChange}: {ids:string[];onChange:(value:string[])=>void}) {
  const [draft, setDraft] = useState('');
  const split = (value: string) => value.split(/[\s,]+/).filter(Boolean);
  const current = ids.join(' ');
  const value = split(draft).join(' ') === current ? draft : current;
  return <label>交易对 ID（空格分隔）<input value={value} onChange={(event) => {
    setDraft(event.target.value);
    onChange(split(event.target.value));
  }} /></label>;
}

function preferredLeaf(signatures: Signatures): Leaf {
  const signature = signatures.quote_volume;
  return { indicator:'quote_volume', market:signature?.markets[0] ?? 'spot', window:'1h', unit:signature?.unit ?? 'USDT', cmp:'gte', value:'0' };
}

function NodeEditor({node,signatures,depth,label,onChange,remove}: {node:Node;signatures:Signatures;depth:number;label:string;onChange:(value:Node)=>void;remove?:()=>void}) {
  const group = 'op' in node;
  const signature = group ? undefined : signatures[node.indicator];
  function selectKind(kind: string) {
    if (kind === 'leaf') { onChange(preferredLeaf(signatures)); return; }
    const op = kind as Operator;
    const children = group ? node.children : [node];
    onChange({ op, children: op === 'NOT' ? children.slice(0,1) : children, minimum: op === 'K_OF_N' ? 1 : undefined });
  }

  return <fieldset className="rule-node">
    <legend>{label}</legend>
    <div className="rule-fields">
      <label>连接方式<select value={group ? node.op : 'leaf'} onChange={(event) => selectKind(event.target.value)}><option value="leaf">单项指标</option>
        {Object.entries(groups).map(([key,name]) => <option key={key} value={key} disabled={!group && depth >= 8}>{name}</option>)}
      </select></label>
      {group && node.op === 'K_OF_N' && <label>最少满足数<input type="number" min={1} max={node.children.length} value={node.minimum ?? 1} onChange={(event) => onChange({...node,minimum:Number(event.target.value)})} /></label>}
      {!group && <>
        <label>指标<select value={node.indicator} onChange={(event) => {
          const indicator = event.target.value, next = signatures[indicator];
          if (next) onChange({...node,indicator,market:next.markets[0],window:next.windows[0],unit:next.unit});
        }}>{Object.entries(signatures).sort(([left],[right])=>left.localeCompare(right)).map(([key]) => <option key={key} value={key}>{names[key] ?? key}</option>)}</select></label>
        <label>市场<select value={node.market} onChange={(event) => onChange({...node,market:event.target.value})}>{(signature?.markets ?? [node.market]).map((kind) => <option key={kind} value={kind}>{markets[kind] ?? kind}</option>)}</select></label>
        <label>窗口<select value={node.window} onChange={(event) => onChange({...node,window:event.target.value})}>{(signature?.windows ?? [node.window]).map((window) => <option key={window}>{window}</option>)}</select></label>
        <label>比较<select value={node.cmp} onChange={(event) => onChange({...node,cmp:event.target.value})}>{Object.entries(comparisons).map(([key,name]) => <option key={key} value={key}>{name}</option>)}</select></label>
        <label>阈值（{node.unit}）<input type="text" inputMode="decimal" value={node.value} onChange={(event) => onChange({...node,value:event.target.value})} /></label>
      </>}
      {remove && <button className="local-action" type="button" onClick={remove}>移除</button>}
    </div>
    {group && <>
      {node.children.map((child,index) => <NodeEditor key={index} node={child} signatures={signatures} depth={depth+1} label={`条件 ${index+1}`} onChange={(value) => onChange({...node,children: node.children.map((current,position) => position===index ? value : current)})} remove={node.children.length > 1 ? () => {
        const children = node.children.filter((_,position)=>position!==index);
        onChange({...node,children,minimum:node.op === 'K_OF_N' ? Math.min(node.minimum ?? 1,children.length) : undefined});
      } : undefined} />)}
      {node.op !== 'NOT' && depth < 8 && <button className="local-action" type="button" onClick={() => onChange({...node,children:[...node.children,preferredLeaf(signatures)]})}>添加条件</button>}
    </>}
  </fieldset>;
}
