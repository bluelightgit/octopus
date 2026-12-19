'use client';
import { useState, type ReactNode } from 'react';
import {
    Activity,
    Gauge,
    ChartNoAxesCombined,
    RefreshCw,
    Square,
    Play,
    Search,
    Radio,
    Clock,
    CircleAlert,
    Settings2,
} from 'lucide-react';
import { useQuery, useMutation } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { apiClient } from '@/api/client';
import { PageWrapper } from '@/components/common/PageWrapper';

const base = '/api/v1/operations';
const panel = 'bg-card rounded-3xl border border-border p-5 custom-shadow min-w-0';
const control = 'bg-background rounded-xl text-sm border px-3 h-9 min-w-0';
const action =
    'inline-flex items-center gap-2 rounded-xl bg-secondary text-secondary-foreground text-sm px-3 h-9 hover:opacity-80 disabled:opacity-50 cursor-pointer';
const tabs = [
    ['live', Activity],
    ['health', Gauge],
    ['usage', ChartNoAxesCombined],
    ['automation', Settings2],
] as const;
type Active = {
    Connection: string;
    Response: string;
    FirstMS: number;
    LastFailure: string;
    ID: string;
    Model: string;
    Actual: string;
    Channel: string;
    Protocol: string;
    ClientIP: string;
    Session: string;
    State: string;
    Started: number;
    Last: number;
    KeyID: number;
    Attempts: number;
    Events: number;
};
type Route = {
    Group: string;
    Channel: string;
    Model: string;
    Host: string;
    State: string;
    Protocol: string;
    Member: number;
    KeyID: number;
    Endpoint: number;
    Delay: number;
    Cooldown: number;
    Capabilities: string[];
};
type Usage = {
    CacheReadCost: number;
    CacheWriteCost: number;
    CacheWriteTokens: number;
    Name: string;
    Calls: number;
    Failures: number;
    Retries: number;
    Unknown: number;
    Media: number;
    Unpriced: number;
    Input: number;
    Output: number;
    Cached: number;
    Reasoning: number;
    Cost: number;
    FirstMs: number;
    P95: number;
};
type Result = { Status: number; FirstMS: number; TotalMS: number; OK: boolean };
const num = (n: number) => n.toLocaleString();
const money = (n: number) => '$' + n.toFixed(5);
function Counters({ values }: { values: [string, string | number][] }) {
    return (
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
            {values.map(([name, value]) => (
                <div className={panel} key={name}>
                    <div className="text-sm text-muted-foreground">{name}</div>
                    <div className="mt-2 font-medium text-lg md:text-2xl tabular-nums break-all">{value}</div>
                </div>
            ))}
        </div>
    );
}
function Section({
    children,
    pending,
    error,
    empty = false,
}: {
    children: ReactNode;
    pending: boolean;
    error: boolean;
    empty?: boolean;
}) {
    const t = useTranslations('operations');
    return pending || error || empty ? (
        <div className={panel + ' flex flex-col gap-3 items-center justify-center text-muted-foreground py-16'}>
            {error ? <CircleAlert /> : <Radio />}
            {t(error ? 'error' : pending ? 'loading' : 'empty')}
        </div>
    ) : (
        children
    );
}
function Reload({ onClick, busy }: { onClick: () => void; busy: boolean }) {
    const t = useTranslations('operations');
    return (
        <button className={action} title={t('refresh')} onClick={onClick}>
            <RefreshCw size={15} className={busy ? 'animate-spin' : ''} />
        </button>
    );
}
function State({ state }: { state: string }) {
    const t = useTranslations('operations');
    return (
        <span
            className={
                'inline-flex items-center gap-1.5 text-xs rounded-full py-1 px-2.5 ' +
                (['ready', 'receiving', 'ok'].includes(state)
                    ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                    : ['cooling', 'waiting'].includes(state)
                      ? 'bg-amber-500/10 text-amber-600'
                      : 'bg-muted text-muted-foreground')
            }
        >
            <span className="rounded-full size-1.5 bg-current" />
            {t(state)}
        </span>
    );
}
function Live() {
    const t = useTranslations('operations');
    const q = useQuery({
        queryKey: ['operations', 'active'],
        queryFn: () => apiClient.get<Active[]>(base + '/active'),
        refetchInterval: 2000,
    });
    const stop = useMutation({
        mutationFn: (id: string) => apiClient.delete(base + '/active/' + id),
        onSettled: () => q.refetch(),
    });
    const rows = q.data ?? [];
    const seconds = (n: number) => Math.max(0, Math.floor((q.dataUpdatedAt - n) / 1000));
    return (
        <div className="space-y-4">
            <Counters
                values={[
                    [t('active'), rows.filter((r) => r.State !== 'idle').length],
                    [t('receiving'), rows.filter((r) => r.State === 'receiving').length],
                    [t('waiting'), rows.filter((r) => r.State === 'waiting').length],
                    [
                        t('connections'),
                        new Set(rows.filter((r) => r.Protocol === 'websocket').map((r) => r.Connection || r.ID)).size,
                    ],
                ]}
            />
            <div className="flex items-center justify-between text-sm text-muted-foreground">
                <span className="flex gap-2 items-center">
                    <Clock size={15} />
                    {t('poll')}
                </span>
                <Reload busy={q.isFetching} onClick={() => q.refetch()} />
            </div>
            {stop.isError && <p className="text-sm text-destructive">{t('stopFailed')}</p>}
            <Section pending={q.isPending} error={q.isError} empty={!rows.length}>
                <div className="grid xl:grid-cols-2 gap-4">
                    {rows.map((r) => (
                        <article key={r.ID} className={panel + ' space-y-4'}>
                            <div className="flex items-center justify-between gap-3">
                                <div className="min-w-0">
                                    <h3 className="font-medium truncate" title={r.Model}>
                                        {r.Model}
                                    </h3>
                                    <div className="text-sm text-muted-foreground break-all">
                                        {r.Channel || '—'} · {r.Actual || '—'}
                                    </div>
                                </div>
                                <State state={r.State} />
                            </div>
                            <div className="flex flex-wrap gap-x-5 gap-y-2 text-sm tabular-nums">
                                {[
                                    [t('duration'), seconds(r.Started) + 's'],
                                    [t('last'), seconds(r.Last) + 's'],
                                    [t('events'), r.Events],
                                    [t('attempts'), r.Attempts],
                                    ...(r.FirstMS ? [[t('latency'), r.FirstMS + ' ms']] : []),
                                ].map(([k, v]) => (
                                    <span key={k}>
                                        <span className="text-muted-foreground">{k} </span>
                                        {v}
                                    </span>
                                ))}
                            </div>
                            <div className="pt-3 border-t flex gap-3 justify-between items-center">
                                <div className="min-w-0 text-xs text-muted-foreground">
                                    <div>
                                        {r.Protocol.toUpperCase()} · Key #{r.KeyID} · {r.ClientIP}
                                    </div>
                                    <p className="truncate mt-1" title={r.Session}>
                                        {r.Session || '—'}
                                    </p>
                                    {r.Response && (
                                        <p className="truncate mt-1" title={r.Response}>
                                            {r.Response}
                                        </p>
                                    )}
                                    {r.LastFailure && (
                                        <p className="truncate mt-1 text-amber-600">
                                            {t('lastFailure')} {r.LastFailure}
                                        </p>
                                    )}
                                </div>
                                <button
                                    disabled={stop.isPending}
                                    className={action + ' text-destructive shrink-0'}
                                    onClick={() => {
                                        if (window.confirm(t(r.Protocol === 'websocket' ? 'confirmWS' : 'confirm')))
                                            stop.mutate(r.ID);
                                    }}
                                >
                                    <Square size={13} />
                                    {t('stop')}
                                </button>
                            </div>
                        </article>
                    ))}
                </div>
            </Section>
        </div>
    );
}
function Check({ row }: { row: Route }) {
    const t = useTranslations('operations');
    const [mode, setMode] = useState('HEAD');
    const test = useMutation({
        mutationFn: () =>
            apiClient.post<Result>(base + '/probe', {
                Group: row.Group,
                Member: row.Member,
                Endpoint: row.Endpoint,
                KeyID: row.KeyID,
                Mode: mode,
            }),
    });
    const result = test.data;
    return (
        <div>
            <div className="flex gap-2">
                <select
                    aria-label={t('protocol')}
                    className={control}
                    disabled={test.isPending}
                    value={mode}
                    onChange={(e) => {
                        test.reset();
                        setMode(e.target.value);
                    }}
                >
                    {row.Capabilities.filter((m) => ['HEAD', 'HTTP', 'SSE', 'WS'].includes(m)).map((m) => (
                        <option key={m}>{m}</option>
                    ))}
                </select>
                <button
                    className={action}
                    disabled={test.isPending}
                    onClick={() => {
                        if (mode === 'HEAD' || window.confirm(t('paid'))) test.mutate();
                    }}
                >
                    <Play size={14} />
                    {test.isPending ? t('testing') : t('probe')}
                </button>
            </div>
            {test.isError ? (
                <p className="text-destructive text-xs">{t('failed')}</p>
            ) : (
                result && (
                    <p className={'text-xs pt-2 ' + (result.OK ? 'text-emerald-600' : 'text-destructive')}>
                        {t(result.OK ? 'ok' : 'failed')} · {result.Status || '—'} ·{' '}
                        {result.FirstMS ? result.FirstMS + ' / ' : ''}
                        {result.TotalMS} ms
                    </p>
                )
            )}
        </div>
    );
}
function Health() {
    const t = useTranslations('operations');
    const [filter, set] = useState('');
    const q = useQuery({
        queryKey: ['operations', 'health'],
        queryFn: () => apiClient.get<Route[]>(base + '/health'),
        refetchInterval: 15000,
    });
    const rows = (q.data ?? []).filter((r) =>
        [r.Channel, r.Model, r.Host, r.Group].join(' ').toLowerCase().includes(filter.trim().toLowerCase()),
    );
    return (
        <div className="space-y-4">
            <div className="flex justify-between items-center gap-2">
                <label className="flex items-center gap-2 min-w-0">
                    <Search size={16} />
                    <input
                        type="search"
                        value={filter}
                        onChange={(e) => set(e.target.value)}
                        placeholder={t('search')}
                        className={control + ' w-72 max-w-full'}
                    />
                </label>
                <Reload onClick={() => q.refetch()} busy={q.isFetching} />
            </div>
            <p className="text-sm text-muted-foreground">{t('healthNote')}</p>
            <Section pending={q.isPending} error={q.isError} empty={!rows.length}>
                <div className={panel + ' divide-y !py-1'}>
                    {rows.map((r) => (
                        <article
                            className="grid lg:grid-cols-[1fr_1fr_1fr_auto] gap-4 py-5 items-center text-sm"
                            key={[r.Group, r.Member, r.KeyID, r.Endpoint].join('/')}
                        >
                            <div className="min-w-0">
                                <p className="font-medium text-base break-all">{r.Group}</p>
                                <p className="text-muted-foreground mt-1 break-all">{r.Model || '—'}</p>
                            </div>
                            <div className="min-w-0">
                                <div className="break-all">
                                    {r.Channel || '—'} {r.KeyID > 0 && ' · Key #' + r.KeyID}
                                </div>
                                <div className="text-muted-foreground mt-1 break-all">
                                    {r.Host} {r.Delay > 0 && ' · ' + r.Delay + ' ms'}
                                </div>
                            </div>
                            <div>
                                <State state={r.State} /> {r.Cooldown > 0 && r.Cooldown + 's'}
                                <div className="text-xs mt-2 text-muted-foreground">
                                    {[r.Protocol, ...r.Capabilities.filter((m) => m !== 'HEAD')]
                                        .filter(Boolean)
                                        .join(' · ')}
                                </div>
                            </div>
                            {r.KeyID > 0 && r.State !== 'disabled' ? <Check row={r} /> : <div />}
                        </article>
                    ))}
                </div>
            </Section>
        </div>
    );
}
function Analysis() {
    const t = useTranslations('operations');
    const [by, setBy] = useState('model'),
        [days, setDays] = useState('1');
    const q = useQuery({
        queryKey: ['operations', 'analytics', by, days],
        queryFn: () => apiClient.get<Usage[]>(base + '/analytics?days=' + days + '&by=' + by),
    });
    const rows = q.data ?? [];
    const sum = (fn: (r: Usage) => number) => rows.reduce((s, r) => s + fn(r), 0);
    const total = sum((r) => r.Cost);
    return (
        <div className="space-y-4">
            <div className="flex items-center gap-2 flex-wrap">
                <select
                    aria-label={t('dimension')}
                    className={control}
                    value={by}
                    onChange={(e) => setBy(e.target.value)}
                >
                    {['model', 'group', 'channel', 'key', 'protocol', 'session'].map((k) => (
                        <option key={k} value={k}>
                            {t(k)}
                        </option>
                    ))}
                </select>
                <select
                    aria-label={t('period')}
                    className={control}
                    value={days}
                    onChange={(e) => setDays(e.target.value)}
                >
                    {[1, 7, 30].map((d) => (
                        <option key={d} value={d}>
                            {t('days', { d })}
                        </option>
                    ))}
                </select>
                <div className="ml-auto">
                    <Reload busy={q.isFetching} onClick={() => q.refetch()} />
                </div>
            </div>
            <Counters
                values={[
                    [t('cost'), money(total)],
                    [t('calls'), num(sum((r) => r.Calls))],
                    [t('tokens'), num(sum((r) => r.Input + r.Output))],
                    [t('cached'), num(sum((r) => r.Cached))],
                ]}
            />
            {!!rows.length && (
                <div className="flex flex-wrap gap-x-6 gap-y-2 text-sm tabular-nums text-muted-foreground">
                    <span>
                        {t('readCost')} {money(sum((r) => r.CacheReadCost))}
                    </span>
                    <span>
                        {t('writeCost')} {money(sum((r) => r.CacheWriteCost))}
                    </span>
                    <span>
                        {t('writeTokens')} {num(sum((r) => r.CacheWriteTokens))}
                    </span>
                    {sum((r) => r.Unpriced) > 0 && (
                        <span className="text-amber-600">
                            {t('price_missing')} · {sum((r) => r.Unpriced)}
                        </span>
                    )}
                </div>
            )}
            <Section pending={q.isPending} error={q.isError} empty={!rows.length}>
                <div className={panel + ' overflow-x-auto'}>
                    <table className="w-full whitespace-nowrap text-sm text-right tabular-nums">
                        <thead className="text-muted-foreground">
                            <tr>
                                {[
                                    by,
                                    'cost',
                                    'calls',
                                    'failures',
                                    'retries',
                                    'input',
                                    'output',
                                    'cached',
                                    'reasoning',
                                    'unknown',
                                    'media',
                                    'unpriced',
                                    'first',
                                    'P95',
                                ].map((k) => (
                                    <th key={k} className="pb-4 px-2 first:text-left font-normal">
                                        {k === 'P95' ? 'P95' : t(k)}
                                    </th>
                                ))}
                            </tr>
                        </thead>
                        <tbody>
                            {rows.map((r) => (
                                <tr key={r.Name} className="border-t">
                                    <td title={r.Name} className="text-left px-2 max-w-52 truncate font-medium">
                                        {r.Name}
                                    </td>
                                    <td className="p-3">
                                        {money(r.Cost)}
                                        <div className="mt-1 h-1 bg-secondary rounded-full">
                                            <div
                                                style={{ width: (total ? (r.Cost / total) * 100 : 0) + '%' }}
                                                className="bg-primary h-full rounded-full"
                                            />
                                        </div>
                                    </td>
                                    {[
                                        r.Calls,
                                        r.Failures,
                                        r.Retries,
                                        r.Input,
                                        r.Output,
                                        r.Cached,
                                        r.Reasoning,
                                        r.Unknown,
                                        r.Media,
                                        r.Unpriced,
                                    ].map((n, i) => (
                                        <td key={i} className="px-2">
                                            {num(n)}
                                        </td>
                                    ))}
                                    <td>{r.FirstMs ? r.FirstMs + ' ms' : '—'}</td>
                                    <td className="pl-3">{r.P95 ? r.P95 + ' ms' : '—'}</td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            </Section>
            <p className="text-sm text-muted-foreground">{t('usageNote')}</p>
        </div>
    );
}
type Policy = { Keep: number; Alerts: boolean; FailurePercent: number; Webhook: boolean };
type Status = { Policy: Policy; Checked: number; Alerts: string[]; Backup: string; HasWebhook: boolean };
function Automation() {
    const t = useTranslations('operations');
    const q = useQuery({
        queryKey: ['operations', 'policy'],
        queryFn: () => apiClient.get<Status>(base + '/policy'),
        refetchInterval: 60000,
    });
    const [draft, set] = useState<Policy>();
    const save = useMutation({
        mutationFn: (p: Policy) => apiClient.post<Status>(base + '/policy', p),
        onSuccess: async () => {
            await q.refetch();
            set(undefined);
        },
    });
    const p = draft ?? q.data?.Policy;
    const apply = (patch: Partial<Policy>) => {
        if (p) set({ ...p, ...patch });
        save.reset();
    };
    return (
        <Section pending={q.isPending} error={q.isError}>
            {p && (
                <form
                    className="grid lg:grid-cols-2 gap-4 text-sm"
                    onSubmit={(e) => {
                        e.preventDefault();
                        save.mutate(p);
                    }}
                >
                    <section className={panel + ' space-y-4'}>
                        <h3 className="font-medium text-base">{t('alerts')}</h3>
                        <label className="flex gap-2">
                            <input
                                type="checkbox"
                                checked={p.Alerts}
                                onChange={(e) => apply({ Alerts: e.target.checked })}
                            />
                            {t('monitor')}
                        </label>
                        <p className="text-muted-foreground leading-6">{t('alertNote')}</p>
                        <label className="flex justify-between gap-2 items-center">
                            {t('threshold')}
                            <input
                                className={control + ' w-24'}
                                type="number"
                                required
                                min={1}
                                max={100}
                                value={p.FailurePercent || ''}
                                onChange={(e) => apply({ FailurePercent: Number(e.target.value) })}
                            />
                        </label>
                        <label className="flex gap-2">
                            <input
                                type="checkbox"
                                checked={p.Webhook}
                                disabled={!q.data?.HasWebhook && !p.Webhook}
                                onChange={(e) => apply({ Webhook: e.target.checked })}
                            />
                            {t('hook')}
                        </label>
                        {!q.data?.HasWebhook && <p className="text-muted-foreground text-xs">{t('hookNote')}</p>}
                    </section>
                    <section className={panel + ' space-y-4'}>
                        <h3 className="font-medium text-base">{t('backup')}</h3>
                        <p className="text-muted-foreground leading-6">{t('backupNote')}</p>
                        <label className="flex justify-between gap-2 items-center">
                            {t('keep')}
                            <input
                                className={control + ' w-24'}
                                type="number"
                                placeholder="0"
                                min={0}
                                max={90}
                                value={p.Keep || ''}
                                onChange={(e) => apply({ Keep: Number(e.target.value) })}
                            />
                        </label>
                        <p className="text-xs text-muted-foreground">{q.data?.Backup || t('noBackup')}</p>
                    </section>
                    <section className={panel + ' lg:col-span-2 flex flex-wrap gap-3 items-center justify-between'}>
                        <div>
                            <p className="text-muted-foreground">
                                {t('lastCheck')}{' '}
                                {q.data?.Checked ? new Date(q.data.Checked * 1000).toLocaleString() : '—'}
                            </p>
                            {q.data?.Alerts.map((code) => (
                                <p className="text-amber-600 mt-2" key={code}>
                                    {t(code)}
                                </p>
                            ))}
                            {save.isError && <p className="text-destructive">{t('failed')}</p>}
                            {save.isSuccess && <p className="text-emerald-600">{t('saved')}</p>}
                        </div>
                        <button
                            className="rounded-xl py-2.5 px-4 cursor-pointer bg-primary text-primary-foreground disabled:opacity-50"
                            disabled={save.isPending}
                        >
                            {save.isPending ? t('testing') : t('savePolicy')}
                        </button>
                    </section>
                </form>
            )}
        </Section>
    );
}
export function Operations() {
    const t = useTranslations('operations');
    const [tab, set] = useState<string>('live');
    return (
        <PageWrapper className="h-full min-h-0 overflow-y-auto overscroll-contain space-y-5 pb-24 md:pb-4 rounded-t-3xl">
            <div className="flex gap-1 rounded-2xl p-1 bg-muted w-fit max-w-full overflow-x-auto">
                {tabs.map(([id, Icon]) => (
                    <button
                        key={id}
                        aria-pressed={id === tab}
                        onClick={() => set(id)}
                        className={
                            'inline-flex items-center justify-center cursor-pointer gap-2 shrink-0 text-sm py-2 px-3 md:px-4 rounded-xl transition-colors ' +
                            (tab === id ? 'bg-card shadow-sm' : 'text-muted-foreground hover:text-foreground')
                        }
                    >
                        <Icon size={16} className="hidden sm:block" />
                        {t(id)}
                    </button>
                ))}
            </div>
            <div>
                {tab === 'live' ? (
                    <Live />
                ) : tab === 'health' ? (
                    <Health />
                ) : tab === 'usage' ? (
                    <Analysis />
                ) : (
                    <Automation />
                )}
            </div>
        </PageWrapper>
    );
}
