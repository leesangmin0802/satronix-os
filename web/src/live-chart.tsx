import { useEffect, useId, useRef, useState } from "react";
import { Card, CardHeader, CardPanel, CardTitle } from "./components/ui/card";
import { ko } from "./messages";
import { formatNumber } from "./status-format";

export type ChartSeries = { label: string; color: string; values: (number | null)[] };

type Point = { x: number; y: number };
const height = 190;
const left = 56;
const right = 12;
const top = 12;
const bottom = 28;
const plotHeight = height - top - bottom;
const timeWindowMs = 120_000;

function groups(values: (number | null)[], timestamps: number[], endTime: number, maximum: number, plotWidth: number): Point[][] {
  const segments: Point[][] = [];
  let current: Point[] = [];
  values.forEach((value, index) => {
    const time = timestamps[index];
    if (value == null || !Number.isFinite(value) || time == null || time < endTime - timeWindowMs) {
      if (current.length) segments.push(current);
      current = [];
      return;
    }
    const x = left + (1 - (endTime - time) / timeWindowMs) * plotWidth;
    const y = top + (1 - Math.max(0, Math.min(value / maximum, 1))) * plotHeight;
    current.push({ x, y });
  });
  if (current.length) segments.push(current);
  return segments;
}

function toPath(points: Point[]): string {
  return points.map((point, index) => `${index === 0 ? "M" : "L"}${point.x},${point.y}`).join(" ");
}

const timeFormatter = new Intl.DateTimeFormat("ko-KR", { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });

export function LiveChart({ title, unit, series, timestamps, maximum }: {
  title: string;
  unit: string;
  series: ChartSeries[];
  timestamps: number[];
  maximum?: number;
}) {
  const id = useId().replace(/:/g, "");
  const plotRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(640);
  useEffect(() => {
    const element = plotRef.current;
    if (!element || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => setWidth(Math.max(200, Math.floor(entry.contentRect.width))));
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  const plotWidth = width - left - right;
  const lastTime = timestamps.at(-1);
  const actual = series.flatMap((item) => item.values.filter((value, index) =>
    lastTime != null && timestamps[index] >= lastTime - timeWindowMs && value != null && Number.isFinite(value)
  )).filter((value): value is number => value != null);
  const largest = actual.length ? Math.max(...actual) : 0;
  const scale = Math.max(1, maximum ?? Math.ceil(largest * 1.2));
  const timeframe = lastTime == null ? [] : [lastTime - timeWindowMs, lastTime - timeWindowMs / 2, lastTime];

  return (
    <Card className="chart-card">
      <CardHeader className="chart-heading">
        <CardTitle render={<h2 />}>{title}</CardTitle>
        <span className="chart-period">{ko.lastTwoMinutes}</span>
      </CardHeader>
      <CardPanel className="chart-panel">
        <div className="chart-legend">
          {series.map((item) => (
            <span key={item.label}><i style={{ background: item.color }} />{item.label}<strong>{formatNumber(item.values.at(-1))} {unit}</strong></span>
          ))}
        </div>
        <div className="chart-plot" ref={plotRef}>
          <svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={`${title} (${unit})`} preserveAspectRatio="xMidYMid meet">
            <defs>
              {series.map((item, index) => <linearGradient id={`${id}-${index}`} key={item.label} x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stopColor={item.color} stopOpacity="0.2" /><stop offset="100%" stopColor={item.color} stopOpacity="0.01" /></linearGradient>)}
            </defs>
            {[0, 1, 2, 3, 4].map((tick) => {
              const y = top + (tick / 4) * plotHeight;
              return <g key={tick}><line x1={left} y1={y} x2={width - right} y2={y} className="chart-gridline" /><text x={left - 8} y={y + 4} textAnchor="end" className="chart-axis">{formatNumber(scale * (1 - tick / 4))}</text></g>;
            })}
            {timeframe.map((time, index) => <text key={index} x={left + (index / 2) * plotWidth} y={height - 6} textAnchor={index === 0 ? "start" : index === 2 ? "end" : "middle"} className="chart-axis">{timeFormatter.format(time)}</text>)}
            {series.map((item, index) => groups(item.values, timestamps, lastTime ?? 0, scale, plotWidth).map((segment, part) => {
              const first = segment[0];
              const last = segment[segment.length - 1];
              const line = toPath(segment);
              return <g key={`${index}-${part}`}>
                {segment.length > 1 && <path d={`${line} L${last.x},${top + plotHeight} L${first.x},${top + plotHeight} Z`} fill={`url(#${id}-${index})`} />}
                <path d={line} stroke={item.color} strokeWidth="2.2" vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" fill="none" />
                <circle cx={last.x} cy={last.y} r="3.5" fill={item.color} stroke="var(--card)" strokeWidth="1.5" />
              </g>;
            }))}
          </svg>
          {!actual.length && <p className="chart-empty">{ko.noSamples}</p>}
        </div>
      </CardPanel>
    </Card>
  );
}
