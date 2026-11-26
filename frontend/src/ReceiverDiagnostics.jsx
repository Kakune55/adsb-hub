import React, { useMemo, useState } from 'react';
import { radarOffset } from './radarAnalysis.js';

const format = (n) => n.toLocaleString('zh-CN', { maximumFractionDigits: 2 });
const stamp = (value) => new Date(value).toLocaleString('zh-CN', { hour12: false, month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' });
const palette = ['#9cdcfe', '#e5bc86', '#89d185'];
const groups = [
  ['接收电平', 'dBFS', [['signal', '信号'], ['noise', '噪声'], ['peak', '峰值信号']]],
  ['估算信噪比', 'dB', [['snr', '信号 − 噪声']]],
  ['调谐器增益', 'dB', [['gain', '增益']]],
  ['接收目标数', '架', [['targets', '有位置'], ['without_position', '无位置']]],
  ['强信号占比', '%', [['strong_pct', '本地已接受报文中的强信号']]],
  ['采样丢失', '样本/统计窗', [['dropped', '丢弃'], ['lost', '丢失']]],
  ['解码器运行时间', '小时', [['uptimeHours', '运行时间']]],
];

export function ReceiverDiagnostics({ history }) {
  const { points, missing, resets } = useMemo(() => {
    let resets = 0, previous;
    const points = history.readings.map((point) => {
      if (Number.isFinite(point.uptime)) {
        if (previous != null && point.uptime < previous) resets++;
        previous = point.uptime;
      }
      const snr = Number.isFinite(point.signal) && Number.isFinite(point.noise) ? point.signal - point.noise : null;
      return { ...point, timestamp: Date.parse(point.at), snr, uptimeHours: point.uptime == null ? null : point.uptime / 3600 };
    });
    const expected = Math.max(0, Math.floor(Date.parse(history.to) / 60000) - Math.ceil(Date.parse(history.from) / 60000));
    const full = points.filter(({ timestamp }) => timestamp >= Date.parse(history.from) && timestamp + 60000 <= Date.parse(history.to)).length;
    return { points, missing: Math.max(0, expected - full), resets };
  }, [history]);
  return <section className="detail-section receiver-diagnostics" aria-label="接收质量历史">
    <h2>接收质量历史</h2>
    <p className="analysis-caption">缺少上报的完整分钟：{missing} · 观测到运行时间回退：{resets} 次</p>
    {groups.map(([title, unit, series]) => <details key={title} open={title === '接收电平' || undefined}>
      <summary>{title}</summary>
      <DiagnosticScatter title={title} unit={unit} series={series} points={points} from={Date.parse(history.from)} to={Date.parse(history.to)} />
    </details>)}
  </section>;
}

function DiagnosticScatter({ title, unit, series, points, from, to }) {
  const paths = useMemo(() => {
    const traces = series.map(([key, label], i) => ({ label, color: palette[i], samples: points.filter((p) => Number.isFinite(p[key])), key }));
    let low = Infinity, high = -Infinity;
    for (const { samples, key } of traces) for (const p of samples) { low = Math.min(low, p[key]); high = Math.max(high, p[key]); }
    if (!Number.isFinite(low)) return null;
    if (low === high) { low -= 1; high += 1; }
    return { low, high, traces: traces.filter(({ samples }) => samples.length).map(({ label, color, samples, key }) => ({ label, color,
      average: samples.reduce((sum, p) => sum + p[key], 0) / samples.length,
      d: samples.map((p) => `M${(32 + 200 * Math.max(0, p.timestamp - from) / (to - from)).toFixed(1)},${(76 - 62 * (p[key] - low) / (high - low)).toFixed(1)}h.01`).join(' '),
    })) };
  }, [points, series, from, to]);
  if (!paths) return <p className="analysis-caption">此时段无此项采样</p>;
  return <>
    <svg viewBox="0 0 240 88" role="img" aria-label={`${title}时间散点图`}>
      <path d="M32 14V76H232 M32 14H232 M32 45H232" className="analysis-grid" />
      {paths.traces.map(({ label, color, d }) => <path key={label} d={d} className="receiver-rate-dots" fill="none" stroke={color} />)}
      <g className="receiver-rate-axis" textAnchor="end">{[paths.high, (paths.high + paths.low) / 2, paths.low].map((n, i) => <text key={i} x="28" y={17 + i * 31}>{format(n)}</text>)}</g>
    </svg>
    <div className="analysis-caption">{paths.traces.map(({ label, color, average }) => <div key={label}><span style={{ color }}>● {label}</span> · 均值 {format(average)} {unit}</div>)}</div>
  </>;
}

export function ReceiverCoverage({ result, onLoad, loading }) {
  const [band, setBand] = useState('all');
  const data = result?.data;
  const sectors = data?.sectors.filter((s) => band === 'all' ? s.band == null : s.band === Number(band)) ?? [];
  const usable = sectors.filter((s) => s.count >= 5);
  const max = Math.max(20, Math.ceil(Math.max(0, ...usable.map((s) => s.km)) / 20) * 20);
  const polar = (sector, km) => radarOffset(sector * 30, km * 84 / max);
  return <details className="detail-section receiver-diagnostics" onToggle={(event) => onLoad(event.currentTarget.open)}>
    <summary>分方向覆盖对比</summary>
    <div className="analysis-actions"><select aria-label="覆盖高度范围" value={band} onChange={(e) => setBand(e.target.value)}>
      <option value="all">所有高度</option><option value="0">低于 10,000 ft（含地面）</option>
      <option value="1">10,000–24,999 ft</option><option value="2">25,000 ft 及以上</option>
    </select></div>
    {usable.length > 0 ? <>
      <svg viewBox="0 0 220 220" role="img" aria-label="分方向接收距离对比图">
        <g transform="translate(110 110)">
          <path d="M-84 0H84 M0 -84V84" className="analysis-grid" />
          {[21, 42, 63, 84].map((r) => <circle key={r} r={r} className="analysis-grid" />)}
          {usable.map(({ recent, sector, km, count }) => {
            const [x, y] = polar(sector, km);
            return <circle key={`${recent}/${sector}`} cx={x} cy={y} r={recent ? 3 : 4.5} fill={recent ? palette[0] : 'none'} stroke={recent ? palette[0] : palette[1]}>
              <title>{sector * 30}° · {format(km)} km · {count} 点</title>
            </circle>;
          })}
          <g className="receiver-rate-axis" textAnchor="middle"><text y="-94">北</text><text x="96" y="3">东</text><text y="101">南</text><text x="-96" y="3">西</text></g>
        </g>
      </svg>
      <p className="analysis-caption"><span style={{ color: palette[0] }}>● 当前时段</span>　<span style={{ color: palette[1] }}>○ 前一时段</span><br />每圈 {max / 4} km · 各方向 P95 · 少于 5 点不画</p>
      <p className="analysis-caption">当前：{stamp(data.mid)} 至 {stamp(data.to)}<br />前一：{stamp(data.from)} 至 {stamp(data.mid)}</p>
    </> : <p className="analysis-caption" role="status">{result?.error ? '覆盖数据加载失败' : loading && !data ? '加载中…' : '此时段或高度没有足够的采样'}</p>}
  </details>;
}
