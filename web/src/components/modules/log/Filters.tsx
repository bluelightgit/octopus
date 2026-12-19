'use client';

import { useMemo, useState, type FormEvent } from 'react';
import { SlidersHorizontal } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useChannelList } from '@/api/endpoints/channel';
import type { LogFilters, RelayLog } from '@/api/endpoints/log';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { cn } from '@/lib/utils';

const choices = {
    protocol: ['http', 'sse', 'websocket'],
    outcome: ['completed', 'failed', 'cancelled', 'incomplete', 'timeout', 'client_disconnected', 'upstream_disconnected'],
};

function counts(filters: LogFilters) {
    const basic = [filters.session_trace_id, filters.client_ip, filters.channel_id].filter(Boolean).length;
    const extra = [filters.protocol, filters.outcome, filters.model, filters.key_name].filter(Boolean).length;
    return { basic, extra, total: basic + extra };
}

export function LogFilterPopover({ filters, logs, onChange }: {
    filters: LogFilters;
    logs: RelayLog[];
    onChange: (filters: LogFilters) => void;
}) {
    const t = useTranslations('log.filters');
    const { data: channels } = useChannelList();
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState(filters);
    const [advanced, setAdvanced] = useState(false);
    const activeCount = counts(filters).total;
    const hiddenCount = advanced ? counts(draft).basic : counts(draft).extra;
    const triggerLabel = activeCount ? t('activeLabel', { count: activeCount }) : t('label');

    const channelOptions = useMemo(() => {
        const options = new Map(channels?.map(({ raw }) => [raw.id, raw.name]));
        for (const log of logs) {
            if (log.channel > 0 && log.channel_name && !options.has(log.channel)) {
                options.set(log.channel, log.channel_name);
            }
        }
        if (draft.channel_id && !options.has(draft.channel_id)) {
            options.set(draft.channel_id, t('channelId', { id: draft.channel_id }));
        }
        return [...options].sort(([, left], [, right]) => left.localeCompare(right));
    }, [channels, draft.channel_id, logs, t]);

    const applyFilters = (next: LogFilters) => {
        onChange(next);
        setOpen(false);
    };

    const submit = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        applyFilters({
            ...draft,
            model: draft.model?.trim() || undefined,
            key_name: draft.key_name?.trim() || undefined,
            session_trace_id: draft.session_trace_id?.trim() || undefined,
            client_ip: draft.client_ip?.trim() || undefined,
        });
    };

    return (
        <Popover open={open} onOpenChange={(nextOpen) => {
            if (nextOpen) {
                setDraft(filters);
                const { basic, extra } = counts(filters);
                setAdvanced(extra > 0 && !basic);
            }
            setOpen(nextOpen);
        }}>
            <PopoverTrigger asChild>
                <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    aria-label={triggerLabel}
                    title={triggerLabel}
                    className={cn(
                        'relative rounded-xl text-muted-foreground hover:bg-transparent hover:text-foreground',
                        'data-[state=open]:bg-primary data-[state=open]:text-primary-foreground',
                        activeCount > 0 && 'text-primary hover:text-primary',
                    )}
                >
                    <SlidersHorizontal className="size-4" aria-hidden />
                    {activeCount > 0 && !open && (
                        <span aria-hidden className="absolute right-1.5 top-1.5 size-1.5 rounded-full bg-primary" />
                    )}
                </Button>
            </PopoverTrigger>
            <PopoverContent
                align="end"
                side="bottom"
                sideOffset={8}
                aria-label={t('label')}
                className="w-64 max-h-[var(--radix-popover-content-available-height)] overflow-y-auto max-w-[calc(100vw-1.5rem)] rounded-2xl border-border/60 bg-card p-3 shadow-xl"
            >
                <form className="grid gap-3" onSubmit={submit}>
                    {advanced ? (
                        <>
                            {(['model', 'key_name'] as const).map(field => (
                                <label key={field} className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                                    {t(field)}
                                    <Input
                                        className="h-8 text-sm"
                                        autoComplete="off"
                                        value={draft[field] ?? ''}
                                        onChange={e => setDraft({ ...draft, [field]: e.target.value })}
                                    />
                                </label>
                            ))}
                            <div className="grid grid-cols-2 gap-2">
                                {(['protocol', 'outcome'] as const).map(field => (
                                    <div key={field} className="grid min-w-0 gap-1.5">
                                        <label htmlFor={field} className="text-xs font-medium text-muted-foreground">{t(field)}</label>
                                        <Select
                                            value={draft[field] || 'any'}
                                            onValueChange={v => setDraft({ ...draft, [field]: v === 'any' ? undefined : v })}
                                        >
                                            <SelectTrigger id={field} size="sm" className="w-full min-w-0 px-2 text-xs">
                                                <SelectValue />
                                            </SelectTrigger>
                                            <SelectContent align="end" className="rounded-xl">
                                                <SelectItem value="any">{t('any')}</SelectItem>
                                                {choices[field].map(v => (
                                                    <SelectItem key={v} value={v}>{field === 'protocol' ? v.toUpperCase() : t('results.' + v)}</SelectItem>
                                                ))}
                                            </SelectContent>
                                        </Select>
                                    </div>
                                ))}
                            </div>
                        </>
                    ) : (
                        <>
                            <div className="grid gap-1.5">
                                <label htmlFor="log-session" className="text-xs font-medium text-muted-foreground">{t('session')}</label>
                                <Input
                                    id="log-session"
                                    value={draft.session_trace_id ?? ''}
                                    maxLength={36}
                                    autoComplete="off"
                                    spellCheck={false}
                                    className="h-8 text-sm"
                                    onChange={(event) => setDraft({ ...draft, session_trace_id: event.target.value })}
                                />
                            </div>
                            <div className="grid gap-1.5">
                                <label htmlFor="log-client-ip" className="text-xs font-medium text-muted-foreground">{t('clientIP')}</label>
                                <Input
                                    id="log-client-ip"
                                    value={draft.client_ip ?? ''}
                                    maxLength={64}
                                    autoComplete="off"
                                    spellCheck={false}
                                    className="h-8 text-sm"
                                    onChange={(event) => setDraft({ ...draft, client_ip: event.target.value })}
                                />
                            </div>
                            <div className="grid gap-1.5">
                                <label htmlFor="log-channel" className="text-xs font-medium text-muted-foreground">{t('channel')}</label>
                                <Select
                                    value={draft.channel_id ? String(draft.channel_id) : 'all'}
                                    onValueChange={(value) => setDraft({ ...draft, channel_id: value === 'all' ? undefined : Number(value) })}
                                >
                                    <SelectTrigger id="log-channel" size="sm" className="w-full">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="all">{t('allChannels')}</SelectItem>
                                        {channelOptions.map(([id, name]) => (
                                            <SelectItem key={id} value={String(id)}>{name}</SelectItem>
                                        ))}
                                    </SelectContent>
                                </Select>
                            </div>
                        </>
                    )}
                    <div className="grid grid-cols-3 gap-2">
                        <Button
                            size="sm" type="button" variant="ghost"
                            className="relative rounded-lg px-1 text-muted-foreground"
                            aria-pressed={advanced}
                            onClick={() => setAdvanced(!advanced)}
                        >
                            {t(advanced ? 'basic' : 'more')}
                            {hiddenCount > 0 && <span className="text-xs text-primary">{hiddenCount}</span>}
                        </Button>
                        <Button size="sm" type="button" variant="outline" className="rounded-lg" onClick={() => applyFilters({})}>
                            {t('reset')}
                        </Button>
                        <Button size="sm" type="submit" className="rounded-lg">{t('apply')}</Button>
                    </div>
                </form>
            </PopoverContent>
        </Popover>
    );
}
