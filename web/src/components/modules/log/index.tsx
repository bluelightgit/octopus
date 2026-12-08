'use client';

import { useCallback, useContext, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { type LogFilters, useLogs } from '@/api/endpoints/log';
import { LogFilterPopover } from './Filters';
import { LogCard } from './Item';
import { LogToolbarTarget } from './toolbar-target';
import { Loader2 } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { VirtualizedGrid } from '@/components/common/VirtualizedGrid';

/**
 * 日志页面组件
 * - 初始加载 pageSize 条历史日志
 * - SSE 实时推送新日志
 * - 滚动自动加载更多
 */
export function Log() {
    const t = useTranslations('log');
    const toolbarTarget = useContext(LogToolbarTarget);
    const [filters, setFilters] = useState<LogFilters>({});
    const { logs, listError, hasMore, isLoading, isLoadingMore, loadMore } = useLogs({ pageSize: 10, filters });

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
            {toolbarTarget && createPortal(
                <LogFilterPopover filters={filters} logs={logs} onChange={setFilters} />,
                toolbarTarget,
            )}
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
                    renderItem={(log) => <LogCard log={log} onFilter={setFilters} />}
                    footer={footer}
                    onReachEnd={handleReachEnd}
                    reachEndEnabled={canLoadMore}
                    reachEndOffset={2}
                />
            </div>
        </div>
    );
}
