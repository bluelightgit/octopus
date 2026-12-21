'use client';
import { useId, useState, type ReactNode } from 'react';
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
    ChevronDown,
} from 'lucide-react';
import { useQuery, useMutation } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { apiClient } from '@/api/client';
import { cn } from '@/lib/utils';
import { HelpTip } from '@/components/common/HelpTip';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { SpendProtection } from './SpendProtection';
import { PageWrapper } from '@/components/common/PageWrapper';

const base = '/api/v1/operations';
const panel = 'bg-card rounded-3xl border border-border p-4 md:p-5 custom-shadow min-w-0';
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
type Metric = [string, string | number, string?];

function Counters({ values }: { values: Metric[] }) {
    return (
        <div className={panel + ' grid grid-cols-2 gap-4 md:grid-cols-4'}>
            {values.map(([name, value, hint]) => (
                <div key={name} className="min-w-0 md:not-first:border-l md:not-first:pl-5">
                    <div className="flex items-center gap-1 text-xs text-muted-foreground sm:text-sm">
                        {name}
                        {hint && <HelpTip label={name}>{hint}</HelpTip>}
                    </div>
                    <div className="mt-1 text-lg font-medium tabular-nums break-all md:text-2xl">{value}</div>
                </div>
            ))}
        </div>
    );
}

function Details({ values }: { values: [string, string | number, 'mobile'?][] }) {
    return (
        <dl className="grid grid-cols-2 gap-x-4 gap-y-3 text-xs tabular-nums md:grid-cols-4">
            {values.map(([name, value, visibility]) => (
                <div key={name} className={cn('min-w-0', visibility === 'mobile' && 'md:hidden')}>
                    <dt className="mb-1 text-muted-foreground">{name}</dt>
                    <dd className="break-all">{value || value === 0 ? value : '—'}</dd>
                </div>
            ))}
        </dl>
    );
}

function Rows<T>({ rows, children }: { rows: T[]; children: (row: T) => ReactNode }) {
    const t = useTranslations('operations');
    const [shown, setShown] = useState(10);
    return (
        <>
            {rows.slice(0, shown).map(children)}
            {shown < rows.length && (
                <div className="py-2 text-center">
                    <Button type="button" variant="ghost" size="sm" onClick={() => setShown(shown + 10)}>
                        {t('more', { count: rows.length - shown })}
                        <ChevronDown className="size-4" />
                    </Button>
                </div>
            )}
        </>
    );
}

function Row({ summary, action, children }: { summary: ReactNode; action?: ReactNode; children: ReactNode }) {
    const [expanded, setExpanded] = useState(false);
    const id = useId();
    return (
        <article>
            <div className="flex items-center gap-3">
                <button
                    type="button"
                    aria-expanded={expanded}
                    aria-controls={id}
                    onClick={() => setExpanded(!expanded)}
                    className="group/row flex min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-lg py-3 text-left text-sm hover:text-primary focus-visible:ring-2 focus-visible:ring-ring"
                >
                    {summary}
                    <ChevronDown className={cn('size-4 shrink-0 text-muted-foreground transition-transform', expanded && 'rotate-180')} />
                </button>
                {action}
            </div>
            <div id={id} hidden={!expanded} className="pb-4">
                {children}
            </div>
        </article>
    );
}

function RowLabel({ name, description }: { name: string; description: string }) {
    return (
        <span className="min-w-0 flex-1">
            <span className="block truncate font-medium group-aria-expanded/row:whitespace-normal group-aria-expanded/row:break-all">{name}</span>
            <span className="mt-1 block truncate text-xs text-muted-foreground group-aria-expanded/row:whitespace-normal group-aria-expanded/row:break-all">{description}</span>
        </span>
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
        <button type="button" className={action} aria-label={t('refresh')} title={t('refresh')} onClick={onClick}>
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
                <span className="flex items-center gap-1.5">
                    <Clock size={15} />
                    {t('autoRefresh')}
                    <HelpTip label={t('live')}>{t('poll')}</HelpTip>
                </span>
                <Reload busy={q.isFetching} onClick={() => q.refetch()} />
            </div>
            {stop.isError && <p className="text-sm text-destructive">{t('stopFailed')}</p>}
            <Section pending={q.isPending} error={q.isError} empty={!rows.length}>
                <div className={panel + ' divide-y !py-1'}>
                    {rows.map((r) => (
                        <Row
                            key={r.ID}
                            summary={
                                <>
                                    <RowLabel
                                        name={r.Model || r.Channel || r.Protocol.toUpperCase()}
                                        description={[r.Channel, r.Protocol.toUpperCase(), 'Key #' + r.KeyID].filter(Boolean).join(' · ')}
                                    />
                                    <span className="hidden text-xs tabular-nums text-muted-foreground md:inline">
                                        {r.FirstMS > 0 && t('latency') + ' ' + r.FirstMS + ' ms · '}
                                        {t('events')} {r.Events}
                                    </span>
                                    <span className="flex shrink-0 flex-col items-end gap-1 tabular-nums sm:flex-row sm:items-center sm:gap-4">
                                        <span className="text-xs text-muted-foreground">{seconds(r.Started)}s</span>
                                        <State state={r.State} />
                                    </span>
                                </>
                            }
                            action={
                                <button
                                    disabled={stop.isPending}
                                    className={action + ' text-destructive shrink-0'}
                                    aria-label={t('stop') + ' ' + (r.Model || r.ID)}
                                    onClick={() => {
                                        if (window.confirm(t(r.Protocol === 'websocket' ? 'confirmWS' : 'confirm')))
                                            stop.mutate(r.ID);
                                    }}
                                >
                                    <Square size={13} />
                                    <span className="hidden sm:inline">{t('stop')}</span>
                                </button>
                            }
                        >
                            <Details values={[
                                [t('model'), r.Actual], ['IP', r.ClientIP], [t('last'), seconds(r.Last) + 's'],
                                [t('attempts'), r.Attempts], [t('events'), r.Events, 'mobile'],
                                [t('latency'), r.FirstMS ? r.FirstMS + ' ms' : '—', 'mobile'],
                            ]} />
                            <div className="mt-3 grid gap-1 break-all text-xs text-muted-foreground">
                                {r.Session && <p>{t('session')} · {r.Session}</p>}
                                {r.Response && <p>Response ID · {r.Response}</p>}
                                {r.LastFailure && <p className="text-amber-600">{t('lastFailure')} · {r.LastFailure}</p>}
                            </div>
                        </Row>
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
            <div className="flex items-center gap-2">
                <Select
                    value={mode}
                    disabled={test.isPending}
                    onValueChange={v => {
                        test.reset();
                        setMode(v);
                    }}
                >
                    <SelectTrigger aria-label={t('protocol')} className="rounded-xl bg-background">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent className="rounded-xl">
                        {row.Capabilities.filter(m => ['HEAD', 'HTTP', 'SSE', 'WS'].includes(m)).map(m => (
                            <SelectItem key={m} value={m}>{m}</SelectItem>
                        ))}
                    </SelectContent>
                </Select>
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
            <div className="flex items-center gap-3">
                <label className="relative min-w-0 flex-1">
                    <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
                    <Input
                        type="search"
                        value={filter}
                        onChange={(e) => set(e.target.value)}
                        placeholder={t('search')}
                        aria-label={t('search')}
                        className="w-full max-w-80 rounded-xl bg-card pl-9"
                    />
                </label>
                <HelpTip label={t('health')}>{t('healthNote')}</HelpTip>
                <Reload onClick={() => q.refetch()} busy={q.isFetching} />
            </div>
            <Section pending={q.isPending} error={q.isError} empty={!rows.length}>
                <div className={panel + ' divide-y !py-1'}>
                    <Rows rows={rows} key={filter}>
                        {r => (
                            <Row
                                key={[r.Group, r.Member, r.KeyID, r.Endpoint].join('/')}
                                summary={
                                    <>
                                        <RowLabel
                                            name={r.Group}
                                            description={[r.Channel, r.KeyID > 0 && 'Key #' + r.KeyID].filter(Boolean).join(' · ')}
                                        />
                                        <span className="hidden min-w-0 flex-1 truncate text-muted-foreground md:block">{r.Host}</span>
                                        <span className="flex shrink-0 flex-col items-end gap-1 sm:flex-row sm:items-center sm:gap-4">
                                            <span className="text-xs tabular-nums text-muted-foreground">
                                                {r.Cooldown > 0 ? r.Cooldown + 's' : r.Delay > 0 ? r.Delay + ' ms' : ''}
                                            </span>
                                            <State state={r.State} />
                                        </span>
                                    </>
                                }
                            >
                                <Details values={[
                                    [t('model'), r.Model], [t('endpoint'), r.Host], [t('protocol'), r.Protocol],
                                    [t('delay'), r.Delay > 0 ? r.Delay + ' ms' : '—'],
                                ]} />
                                <div className="mt-3 flex flex-wrap items-center gap-3">
                                    <p className="min-w-0 flex-auto break-words text-xs text-muted-foreground">
                                        {r.Capabilities.join(' · ')}
                                    </p>
                                    {r.KeyID > 0 && r.State !== 'disabled' && <Check row={r} />}
                                </div>
                            </Row>
                        )}
                    </Rows>
                </div>
            </Section>
        </div>
    );
}
const usageColumns = 'grid grid-cols-[minmax(0,1fr)_28%_17%] md:grid-cols-[minmax(0,1fr)_18%_12%_12%_14%_14%] items-center gap-2 text-right';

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
    const unpriced = sum(r => r.Unpriced);
    return (
        <div className="space-y-4">
            <div className="flex items-center gap-2">
                <Select value={by} onValueChange={setBy}>
                    <SelectTrigger aria-label={t('dimension')} className="min-w-0 rounded-xl bg-card max-sm:gap-1 max-sm:px-2 max-sm:text-xs">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent className="rounded-xl">
                        {['model', 'group', 'channel', 'key', 'protocol', 'session'].map(k => (
                            <SelectItem key={k} value={k}>{t(k)}</SelectItem>
                        ))}
                    </SelectContent>
                </Select>
                <Select value={days} onValueChange={setDays}>
                    <SelectTrigger aria-label={t('period')} className="min-w-0 rounded-xl bg-card max-sm:gap-1 max-sm:px-2 max-sm:text-xs">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent className="rounded-xl">
                        {[1, 7, 30].map(d => (
                            <SelectItem key={d} value={String(d)}>{t('days', { d })}</SelectItem>
                        ))}
                    </SelectContent>
                </Select>
                <div className="ml-auto flex items-center gap-1 sm:gap-3">
                    <HelpTip label={t('usage')}>{t('usageNote')}</HelpTip>
                    <Reload busy={q.isFetching} onClick={() => q.refetch()} />
                </div>
            </div>
            <Counters
                values={[
                    [t('cost'), money(total)],
                    [t('calls'), num(sum((r) => r.Calls))],
                    [t('tokens'), num(sum((r) => r.Input + r.Output))],
                    [t('cached'), num(sum((r) => r.Cached)), [
                        t('readCost') + ' ' + money(sum(r => r.CacheReadCost)),
                        t('writeCost') + ' ' + money(sum(r => r.CacheWriteCost)),
                        t('writeTokens') + ' ' + num(sum(r => r.CacheWriteTokens)),
                    ].join('\n')],
                ]}
            />
            {unpriced > 0 && (
                <p className="flex items-center gap-2 text-xs text-amber-700 dark:text-amber-400">
                    <CircleAlert size={14} />{t('price_missing')} · {num(unpriced)}
                </p>
            )}
            <Section pending={q.isPending} error={q.isError} empty={!rows.length}>
                <div className={panel + ' divide-y !py-1'}>
                    <div className={usageColumns + ' py-3 pr-6 text-xs text-muted-foreground'}>
                        {[by, 'cost', 'calls', 'failures', 'input', 'output'].map((k, i) => (
                            <span key={k} className={cn('first:text-left', i >= 3 && 'hidden md:block')}>{t(k)}</span>
                        ))}
                    </div>
                    <Rows rows={rows} key={by + days}>
                        {r => (
                            <Row
                                key={r.Name}
                                summary={
                                    <span className={usageColumns + ' min-w-0 flex-1 text-xs tabular-nums sm:text-sm group-aria-expanded/row:*:whitespace-normal group-aria-expanded/row:*:break-all'}>
                                        <span className="truncate text-left font-medium">{r.Name || '—'}</span>
                                        <span className="truncate">
                                            {money(r.Cost)}
                                            <span className="mt-1 block h-1 overflow-hidden rounded-full bg-secondary">
                                                <span
                                                    style={{ width: (total ? (r.Cost / total) * 100 : 0) + '%' }}
                                                    className="block h-full rounded-full bg-primary"
                                                />
                                            </span>
                                        </span>
                                        <span className="truncate">{num(r.Calls)}</span>
                                        {[r.Failures, r.Input, r.Output].map((n, i) => (
                                            <span className="hidden truncate md:block" key={i}>{num(n)}</span>
                                        ))}
                                    </span>
                                }
                            >
                                <Details values={[
                                    [t('input'), num(r.Input), 'mobile'], [t('output'), num(r.Output), 'mobile'],
                                    [t('failures'), num(r.Failures), 'mobile'], [t('retries'), num(r.Retries)],
                                    [t('cached'), num(r.Cached)], [t('reasoning'), num(r.Reasoning)],
                                    [t('readCost'), money(r.CacheReadCost)], [t('writeCost'), money(r.CacheWriteCost)],
                                    [t('writeTokens'), num(r.CacheWriteTokens)], [t('unknown'), num(r.Unknown)],
                                    [t('media'), num(r.Media)], [t('unpriced'), num(r.Unpriced)],
                                    [t('first'), r.FirstMs ? r.FirstMs + ' ms' : '—'], ['P95', r.P95 ? r.P95 + ' ms' : '—'],
                                ]} />
                            </Row>
                        )}
                    </Rows>
                </div>
            </Section>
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
                        <h3 className="flex items-center gap-2 text-base font-medium">
                            {t('alerts')}
                            <HelpTip label={t('alerts')}>{t('alertNote')}</HelpTip>
                        </h3>
                        <div className="flex items-center justify-between gap-2">
                            <label htmlFor="monitor">{t('monitor')}</label>
                            <Switch id="monitor" checked={p.Alerts} onCheckedChange={Alerts => apply({ Alerts })} />
                        </div>
                        <label className="flex items-center justify-between gap-3">
                            {t('threshold')}
                            <Input
                                className="h-8 w-20 shrink-0 rounded-xl"
                                type="number"
                                required
                                min={1}
                                max={100}
                                value={p.FailurePercent || ''}
                                onChange={e => apply({ FailurePercent: Number(e.target.value) })}
                            />
                        </label>
                        <div className="flex items-center gap-2">
                            <label htmlFor="webhook">{t('hook')}</label>
                            <HelpTip label={t('hook')}>{t('hookNote')}</HelpTip>
                            <Switch
                                id="webhook"
                                className="ml-auto"
                                checked={p.Webhook}
                                disabled={!q.data?.HasWebhook && !p.Webhook}
                                onCheckedChange={Webhook => apply({ Webhook })}
                            />
                        </div>
                    </section>
                    <section className={panel + ' space-y-4'}>
                        <h3 className="flex items-center gap-2 text-base font-medium">
                            {t('backup')}
                            <HelpTip label={t('backup')}>{t('backupNote')}</HelpTip>
                        </h3>
                        <label className="flex items-center justify-between gap-3">
                            {t('keep')}
                            <Input
                                className="h-8 w-20 shrink-0 rounded-xl"
                                type="number"
                                placeholder="0"
                                min={0}
                                max={90}
                                value={p.Keep || ''}
                                onChange={e => apply({ Keep: Number(e.target.value) })}
                            />
                        </label>
                        <p className="break-all text-xs text-muted-foreground">{q.data?.Backup || t('noBackup')}</p>
                    </section>
                    <section className={panel + ' flex flex-wrap items-center justify-between gap-3 lg:col-span-2'}>
                        <div className="min-w-0 space-y-1">
                            <p className="text-muted-foreground">
                                {t('lastCheck')} {q.data?.Checked ? new Date(q.data.Checked * 1000).toLocaleString() : '—'}
                            </p>
                            {q.data?.Alerts.map(code => (
                                <p className="flex items-center gap-1.5 text-xs text-amber-700 dark:text-amber-400" key={code}>
                                    <CircleAlert className="size-3.5 shrink-0" />
                                    {t(code)}
                                </p>
                            ))}
                            {save.isError && <p role="alert" className="text-destructive">{t('failed')}</p>}
                            {save.isSuccess && <p role="status" className="text-emerald-600">{t('saved')}</p>}
                        </div>
                        <Button className="w-full rounded-xl sm:w-auto" disabled={save.isPending}>
                            {save.isPending ? t('testing') : t('savePolicy')}
                        </Button>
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
            <div className="grid grid-cols-4 gap-1 rounded-2xl p-1 bg-muted sm:flex sm:w-fit">
                {tabs.map(([id, Icon]) => (
                    <button
                        key={id}
                        aria-pressed={id === tab}
                        onClick={() => set(id)}
                        className={
                            'inline-flex min-w-0 items-center justify-center cursor-pointer gap-2 text-xs sm:text-sm py-2 px-0.5 sm:px-3 md:px-4 rounded-xl transition-colors ' +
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
                    <div className="space-y-4">
                        <SpendProtection />
                        <Automation />
                    </div>
                )}
            </div>
        </PageWrapper>
    );
}
