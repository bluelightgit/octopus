'use client';

import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { ChevronDown, CircleAlert, ShieldCheck } from 'lucide-react';
import { apiClient } from '@/api/client';
import { HelpTip } from '@/components/common/HelpTip';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

type Cap = { Daily: number; Monthly: number };
type Totals = Cap & { Hourly: number; Pending: number };
type Policy = {
    Enforce: boolean;
    BlockUnpriced: boolean;
    Paused: boolean;
    Hourly: number;
    Minimum: number;
    Global: Cap;
    NewKey: Cap;
    Channels: Record<string, Cap>;
};
type Report = {
    Policy: Policy;
    Global: Totals;
    Channels: Record<string, Totals>;
    Names: Record<string, string>;
    Alerts: string[];
};

const url = '/api/v1/operations/spend';
const queryKey = ['operations', 'spend'];
const empty = { Daily: 0, Monthly: 0 };
const money = (n: number) => '$' + (n || 0).toLocaleString('en-US', { maximumFractionDigits: 6 });
const field = 'flex min-w-0 items-center justify-between gap-3';

function Amount({ label, value, change, hint }: {
    label: string; value: number; change: (v: number) => void; hint?: string;
}) {
    return (
        <label className={field}>
            <span>{label}</span>
            <Input type="number" step="any" min={0} max={1e12} placeholder={hint || '0'}
                value={value || ''} onChange={e => change(Number(e.target.value))}
                className="h-8 w-24 shrink-0 rounded-xl tabular-nums" />
        </label>
    );
}

function Caps({ cap, change }: { cap: Cap; change: (v: Cap) => void }) {
    const t = useTranslations('operations');
    return (
        <>
            <Amount label={t('dailyUSD')} value={cap.Daily} change={Daily => change({ ...cap, Daily })} />
            <Amount label={t('monthlyUSD')} value={cap.Monthly} change={Monthly => change({ ...cap, Monthly })} />
        </>
    );
}

function Summary({ totals }: { totals?: Totals }) {
    const t = useTranslations('operations');
    return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums text-muted-foreground">
            <span>{t('todayUSD')} {money(totals?.Daily || 0)}</span>
            <span>{t('monthUSD')} {money(totals?.Monthly || 0)}</span>
            {!!totals?.Pending && <span>{t('heldUSD')} {money(totals.Pending)}</span>}
        </span>
    );
}

export function SpendProtection() {
    const t = useTranslations('operations');
    const cache = useQueryClient();
    const [open, expand] = useState(false);
    const [selected, select] = useState('');
    const [draft, set] = useState<Policy>();
    const q = useQuery({
        queryKey, queryFn: () => apiClient.get<Report>(url), refetchInterval: 30000,
    });
    const save = useMutation({
        mutationFn: (p: Policy) => apiClient.post<Report>(url, p),
        onSuccess: (next) => {
            cache.setQueryData(queryKey, next);
            set(undefined);
        },
    });
    const data = q.data;
    if (!data) return q.isError ? <p className="text-sm text-destructive">{t('failed')}</p> : null;
    const p = draft ?? data.Policy;
    const apply = (patch: Partial<Policy>) => {
        set({ ...p, ...patch });
        save.reset();
    };
    const channel = data.Names[selected] ? selected : Object.keys(data.Names)[0];
    const cap = p.Channels[channel] || empty;
    const mode = data.Policy.Paused ? 'spend_paused' : data.Policy.Enforce ? 'strictBudget' : 'warnBudget';
    return (
        <section className="min-w-0 space-y-2 sm:space-y-3 rounded-3xl border border-border bg-card p-4 text-sm custom-shadow md:p-5">
            <button type="button" className="flex w-full items-center gap-3 text-left" aria-expanded={open} onClick={() => expand(!open)}>
                <ShieldCheck className="size-5 shrink-0" />
                <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-1">
                    <span className="text-base font-medium">{t('spendTitle')}</span>
                    <Summary totals={data.Global} />
                </span>
                <span className="max-w-28 text-xs text-muted-foreground">{t(mode)}</span>
                <ChevronDown className={'size-4 shrink-0 transition-transform ' + (open ? 'rotate-180' : '')} />
            </button>
            {data.Alerts.filter(a => a !== 'paused').map(a => (
                <p key={a} className="flex items-center gap-1.5 text-xs text-amber-700 dark:text-amber-400">
                    <CircleAlert className="size-3.5 shrink-0" />{t('spend_' + a)}
                </p>
            ))}
            {open && (
                <form onSubmit={e => {
                    e.preventDefault();
                    if (p.Paused !== data.Policy.Paused && !window.confirm(t(p.Paused ? 'confirmPause' : 'confirmResume'))) return;
                    if (!data.Policy.Enforce && p.Enforce && !window.confirm(t('confirmStrict'))) return;
                    save.mutate(p);
                }}>
                    <fieldset disabled={save.isPending} className="grid min-w-0 gap-3 border-t pt-3 lg:grid-cols-2 lg:gap-5 lg:pt-4">
                        <div className="min-w-0 space-y-2 sm:space-y-3">
                            <h4 className="flex items-center gap-1 font-medium lg:h-8">
                                {t('gatewayCaps')} <HelpTip label={t('gatewayCaps')}>{t('budgetNote')}</HelpTip>
                                <span className="ml-auto text-xs text-muted-foreground">{t('hourSpend')} {money(data.Global.Hourly)}</span>
                            </h4>
                            <Caps cap={p.Global} change={Global => apply({ Global })} />
                            <Amount label={t('hourlyUSD')} value={p.Hourly} change={Hourly => apply({ Hourly })} />
                            <Amount label={t('minUSD')} hint="0.01" value={p.Minimum} change={Minimum => apply({ Minimum })} />
                        </div>
                        <div className="min-w-0 space-y-2 sm:space-y-3">
                            <div className={field}>
                                <h4 className="shrink-0 font-medium">{t('channelCaps')}</h4>
                                {channel && (
                                    <Select value={channel} onValueChange={select}>
                                        <SelectTrigger aria-label={t('channelCaps')} className="h-8 min-w-0 max-w-[65%] rounded-xl">
                                            <SelectValue />
                                        </SelectTrigger>
                                        <SelectContent>
                                            {Object.entries(data.Names).map(([id, name]) => (
                                                <SelectItem key={id} value={id}>
                                                    {name}{p.Channels[id] ? ' · $' : ''}
                                                </SelectItem>
                                            ))}
                                        </SelectContent>
                                    </Select>
                                )}
                            </div>
                            {channel ? <>
                                <Summary totals={data.Channels[channel]} />
                                <Caps cap={cap} change={v => {
                                    const Channels = { ...p.Channels };
                                    if (v.Monthly || v.Daily) Channels[channel] = v;
                                    else delete Channels[channel];
                                    apply({ Channels });
                                }} />
                            </> : <p className="text-xs text-muted-foreground">{t('emptyChannels')}</p>}
                            <details className="space-y-3">
                                <summary className="cursor-pointer text-xs text-muted-foreground">{t('keyTemplate')}</summary>
                                <p className="text-xs text-muted-foreground">{t('templateNote')}</p>
                                <Caps cap={p.NewKey} change={NewKey => apply({ NewKey })} />
                            </details>
                        </div>
                        <div className="grid gap-2 border-t pt-3 sm:grid-cols-3 sm:gap-3 sm:pt-4 lg:col-span-2">
                            <div className={field}>
                                <div className="flex items-center gap-1">
                                    <label htmlFor="budget-enforce">{t('strictBudget')}</label>
                                    <HelpTip label={t('strictBudget')}>{t('estimateNote')}</HelpTip>
                                </div>
                                <Switch id="budget-enforce" checked={p.Enforce} onCheckedChange={Enforce => apply({ Enforce })} />
                            </div>
                            <label className={field}>{t('denyUnpriced')}
                                <Switch disabled={!p.Enforce} checked={p.BlockUnpriced} onCheckedChange={BlockUnpriced => apply({ BlockUnpriced })} />
                            </label>
                            <label className={field}>{t('pauseBudget')}
                                <Switch checked={p.Paused} onCheckedChange={Paused => apply({ Paused })} />
                            </label>
                        </div>
                        <div className="flex flex-wrap items-center justify-end gap-3 lg:col-span-2">
                            {save.isError && <p role="alert" className="text-destructive">{t('failed')}</p>}
                            {save.isSuccess && <p role="status" className="text-emerald-600">{t('saved')}</p>}
                            <Button className="rounded-xl" disabled={!draft || save.isPending}>{t('saveBudget')}</Button>
                        </div>
                    </fieldset>
                </form>
            )}
        </section>
    );
}
