'use client';

import { useCallback, useMemo, useState } from 'react';
import { useChannelList } from '@/api/endpoints/channel';
import { type LogFilters, useLogs } from '@/api/endpoints/log';
import { LogCard } from './Item';
import { Loader2 } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { VirtualizedGrid } from '@/components/common/VirtualizedGrid';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';

/**
 * 日志页面组件
 * - 初始加载 pageSize 条历史日志
 * - SSE 实时推送新日志
 * - 滚动自动加载更多
 */
export function Log() {
    const t = useTranslations('log');
    const [draft, setDraft] = useState<LogFilters>({});
    const [filters, setFilters] = useState<LogFilters>({});
    const { data: channels } = useChannelList();
    const { logs, listError, hasMore, isLoading, isLoadingMore, loadMore } = useLogs({ pageSize: 10, filters });

    const channelOptions = useMemo(() => {
        const options = new Map(channels?.map(({ raw }) => [raw.id, raw.name]));
        for (const log of logs) {
            if (log.channel > 0 && log.channel_name && !options.has(log.channel)) {
                options.set(log.channel, log.channel_name);
            }
        }
        if (draft.channel_id && !options.has(draft.channel_id)) {
            options.set(draft.channel_id, t('filters.channelId', { id: draft.channel_id }));
        }
        return [...options].sort(([, left], [, right]) => left.localeCompare(right));
    }, [channels, draft.channel_id, logs, t]);

    const filterBySession = useCallback((sessionTraceID: string) => {
        const sessionFilter = { session_trace_id: sessionTraceID };
        setDraft(sessionFilter);
        setFilters(sessionFilter);
    }, []);

    const canLoadMore = hasMore && !isLoading && !isLoadingMore && logs.length > 0;
    const handleReachEnd = useCallback(() => {
        if (!canLoadMore) return;
        void loadMore();
    }, [canLoadMore, loadMore]);

    const footer = useMemo(() => {
        if (isLoading || isLoadingMore) {
            return (
                <div className="flex justify-center py-4">
                    <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
            );
        }
        if (!hasMore && logs.length > 0) {
            return (
                <div className="flex justify-center py-4">
                    <span className="text-sm text-muted-foreground">{t('list.noMore')}</span>
                </div>
            );
        }
        return null;
    }, [hasMore, isLoading, isLoadingMore, logs.length, t]);

    return (
        <div className="flex h-full min-h-0 flex-col gap-4">
            <form
                aria-label={t('filters.label')}
                className="grid shrink-0 items-end gap-3 rounded-2xl border bg-card p-4 sm:grid-cols-2 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_auto]"
                onSubmit={(event) => {
                    event.preventDefault();
                    setFilters({ ...draft, session_trace_id: draft.session_trace_id?.trim(), client_ip: draft.client_ip?.trim() });
                }}
            >
                <div className="space-y-1.5">
                    <label htmlFor="log-session" className="text-sm font-medium">{t('filters.session')}</label>
                    <Input id="log-session" value={draft.session_trace_id ?? ''} maxLength={36} autoComplete="off"
                        onChange={(event) => setDraft({ ...draft, session_trace_id: event.target.value })} />
                </div>
                <div className="space-y-1.5">
                    <label htmlFor="log-client-ip" className="text-sm font-medium">{t('filters.clientIP')}</label>
                    <Input id="log-client-ip" value={draft.client_ip ?? ''} maxLength={64} autoComplete="off"
                        onChange={(event) => setDraft({ ...draft, client_ip: event.target.value })} />
                </div>
                <div className="space-y-1.5">
                    <label htmlFor="log-channel" className="text-sm font-medium">{t('filters.channel')}</label>
                    <Select value={draft.channel_id ? String(draft.channel_id) : 'all'}
                        onValueChange={(value) => setDraft({ ...draft, channel_id: value === 'all' ? undefined : Number(value) })}>
                        <SelectTrigger id="log-channel" className="w-full">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            <SelectItem value="all">{t('filters.allChannels')}</SelectItem>
                            {channelOptions.map(([id, name]) => (
                                <SelectItem key={id} value={String(id)}>{name}</SelectItem>
                            ))}
                        </SelectContent>
                    </Select>
                </div>
                <div className="flex gap-2">
                    <Button type="submit">{t('filters.apply')}</Button>
                    <Button type="button" variant="outline" onClick={() => { setDraft({}); setFilters({}); }}>
                        {t('filters.reset')}
                    </Button>
                </div>
            </form>
            {listError && <p role="alert" className="text-sm text-destructive">{t('list.failed', { message: listError.message })}</p>}
            {!isLoading && !listError && logs.length === 0 && (
                <p className="py-8 text-center text-sm text-muted-foreground">{t('list.empty')}</p>
            )}
            <div className="min-h-0 flex-1">
                <VirtualizedGrid
                    key={JSON.stringify(filters)}
                    items={logs}
                    layout="list"
                    columns={{ default: 1 }}
                    estimateItemHeight={80}
                    overscan={8}
                    getItemKey={(log) => `log-${log.id}`}
                    renderItem={(log) => <LogCard log={log} onFilterBySession={filterBySession} />}
                    footer={footer}
                    onReachEnd={handleReachEnd}
                    reachEndEnabled={canLoadMore}
                    reachEndOffset={2}
                />
            </div>
        </div>
    );
}
