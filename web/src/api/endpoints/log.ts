import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiClient, API_BASE_URL } from '../client';
import { logger } from '@/lib/logger';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

/**
 * 尝试状态
 */
export type AttemptStatus = 'success' | 'failed' | 'circuit_break' | 'skipped';

/**
 * 单次渠道尝试信息
 */
export interface ChannelAttempt {
    channel_id: number;
    channel_key_id?: number;
    channel_name: string;
    model_name: string;
    attempt_num: number;    // 第几次尝试
    status: AttemptStatus;
    duration: number;       // 耗时(毫秒)
    sticky?: boolean;
    msg?: string;
}

/**
 * 日志数据
 */
export interface RelayLog {
    protocol?: string;
    outcome?: string;
    id: number;
    time: number;                // 时间戳
    request_model_name: string;  // 请求模型名称
    request_api_key_name?: string; // 请求使用的 API Key 名称
    session_trace_id?: string;
    client_ip?: string;
    channel: number;             // 实际使用的渠道ID
    channel_name: string;        // 渠道名称
    actual_model_name: string;   // 实际使用模型名称
    input_tokens: number;        // 输入Token
    output_tokens: number;       // 输出Token
    ftut: number;                // 首字时间(毫秒)
    upstream_first_event_ms?: number;
    client_first_write_ms?: number;
    upstream_event_count?: number;
    upstream_event_types?: string[];
    client_chunk_count?: number;
    terminal_seen?: boolean;
    failure_stage?: string;
    execution_trace?: string[];
    use_time: number;            // 总用时(毫秒)
    cost: number;                // 消耗费用
    request_content: string;     // 请求内容
    response_content: string;    // 响应内容
    media_body_summary?: boolean;
    request_content_truncated?: boolean;
    response_content_truncated?: boolean;
    request_body_ref?: string;
    response_body_ref?: string;
    request_body_size?: number;
    response_body_size?: number;
    request_body_sha256?: string;
    response_body_sha256?: string;
    request_body_encoding?: string;
    response_body_encoding?: string;
    request_body_storage_error?: string;
    response_body_storage_error?: string;
    error: string;               // 错误信息
    attempts?: ChannelAttempt[]; // 所有尝试记录
    total_attempts?: number;     // 总尝试次数
}

export type RelayLogBodyKind = 'request' | 'response';

/** 获取日志正文的原始响应，服务端会在这里合并内联正文和外部正文文件。 */
export function fetchRelayLogBody(id: number, kind: RelayLogBodyKind): Promise<Response> {
    const params = new URLSearchParams({ kind });
    return apiClient.raw(`/api/v1/log/${encodeURIComponent(String(id))}/body?${params.toString()}`);
}

/**
 * 日志列表查询参数
 */
export interface LogFilters {
    protocol?: string;
    outcome?: string;
    key_name?: string;
    model?: string;
    session_trace_id?: string;
    client_ip?: string;
    channel_id?: number;
    start_time?: number;
    end_time?: number;
}

function logFilterParams(filters: LogFilters): URLSearchParams {
    const params = new URLSearchParams();
    for (const [key, value] of Object.entries(filters)) {
        if (value !== undefined && value !== '') params.set(key, String(value));
    }
    params.sort();
    return params;
}

/**
 * 清空日志 Hook
 * 
 * @example
 * const clearLogs = useClearLogs();
 * 
 * clearLogs.mutate();
 */
export function useClearLogs() {
    const queryClient = useQueryClient();

    return useMutation({
        mutationFn: async () => {
            return apiClient.delete<null>('/api/v1/log/clear');
        },
        onSuccess: () => {
            logger.log('日志清空成功');
            queryClient.setQueriesData<RelayLog[]>({ queryKey: ['logs', 'live'] }, []);
            queryClient.invalidateQueries({ queryKey: ['logs'] });
        },
        onError: (error) => {
            logger.error('日志清空失败:', error);
        },
    });
}

const logsInfiniteQueryKey = (pageSize: number, filterQuery: string) => ['logs', 'infinite', pageSize, filterQuery] as const;
const logsLiveQueryKey = (filterQuery: string) => ['logs', 'live', filterQuery] as const;

/**
 * 日志管理 Hook
 * 整合初始加载、SSE 实时推送、滚动加载更多
 * 
 * @example
 * const { logs, isConnected, hasMore, isLoadingMore, loadMore, clear } = useLogs();
 * 
 * // logs 自动包含历史日志和实时日志，按时间倒序
 * logs.forEach(log => console.log(log.request_model_name));
 * 
 * // 滚动到底部时加载更多
 * if (hasMore && !isLoadingMore) loadMore();
 */
export function useLogs(options: { pageSize?: number; filters?: LogFilters } = {}) {
    const { pageSize = 20, filters = {} } = options;
    const filterQuery = logFilterParams(filters).toString();

    const [isConnected, setIsConnected] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const eventSourceRef = useRef<EventSource | null>(null);

    const queryClient = useQueryClient();
    const { data: liveLogs } = useQuery<RelayLog[]>({
        queryKey: logsLiveQueryKey(filterQuery),
        enabled: false,
        initialData: [],
    });

    const logsQuery = useInfiniteQuery({
        queryKey: logsInfiniteQueryKey(pageSize, filterQuery),
        initialPageParam: 0,
        queryFn: async ({ pageParam }) => {
            const params = new URLSearchParams(filterQuery);
            if (pageParam > 0) params.set('before_id', String(pageParam));
            params.set('page_size', String(pageSize));
            return (await apiClient.get<RelayLog[] | null>(`/api/v1/log/list?${params.toString()}`)) ?? [];
        },
        getNextPageParam: (lastPage) => lastPage.length === pageSize ? lastPage.at(-1)?.id : undefined,
        refetchOnWindowFocus: false,
        refetchOnMount: 'always',
    });

    const logs = useMemo(() => {
        const pages = logsQuery.data?.pages ?? [];
        const seen = new Set<number>();
        const merged: RelayLog[] = [];

        for (const page of [liveLogs, ...pages]) {
            for (const log of page) {
                if (seen.has(log.id)) continue;
                seen.add(log.id);
                merged.push(log);
            }
        }

        merged.sort((a, b) => b.id - a.id);
        return merged;
    }, [liveLogs, logsQuery.data]);

    const loadMore = useCallback(async () => {
        if (!logsQuery.hasNextPage) return;
        if (logsQuery.isFetchingNextPage) return;

        try {
            await logsQuery.fetchNextPage();
        } catch (e) {
            logger.error('加载更多日志失败:', e);
        }
    }, [logsQuery]);

    useEffect(() => {
        let cancelled = false;
        let delay = 1000;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const retry = () => {
            if (cancelled || timer) return;
            timer = setTimeout(() => {
                timer = undefined;
                void connect();
            }, delay);
            delay = Math.min(delay * 2, 30000);
        };

        const connect = async () => {
            try {
                const { token } = await apiClient.get<{ token: string }>('/api/v1/log/stream-token');
                if (cancelled) return;

                const params = new URLSearchParams(filterQuery);
                params.set('token', token);
                const eventSource = new EventSource(`${API_BASE_URL}/api/v1/log/stream?${params.toString()}`);
                eventSourceRef.current = eventSource;

                eventSource.onopen = () => {
                    if (cancelled) return;
                    delay = 1000;
                    setIsConnected(true);
                    setError(null);
                    void queryClient.invalidateQueries({ queryKey: logsInfiniteQueryKey(pageSize, filterQuery), exact: true });
                };

                eventSource.onmessage = (event) => {
                    if (cancelled) return;
                    try {
                        const log: RelayLog = JSON.parse(event.data);
                        queryClient.setQueryData<RelayLog[]>(logsLiveQueryKey(filterQuery), (old) => [log, ...(old ?? [])]);
                    } catch (e) {
                        logger.error('解析日志数据失败:', e);
                    }
                };

                eventSource.onerror = () => {
                    if (cancelled) return;
                    setIsConnected(false);
                    setError(new Error('SSE 连接断开'));
                    eventSource.close();
                    eventSourceRef.current = null;
                    retry();
                };
            } catch (e) {
                if (cancelled) return;
                setError(e instanceof Error ? e : new Error('获取 stream token 失败'));
                logger.error('获取 stream token 失败:', e);
                retry();
            }
        };

        connect();

        return () => {
            cancelled = true;
            clearTimeout(timer);
            eventSourceRef.current?.close();
            eventSourceRef.current = null;
            setIsConnected(false);
        };
    }, [pageSize, filterQuery, queryClient]);

    const clear = useCallback(() => {
        queryClient.removeQueries({ queryKey: logsInfiniteQueryKey(pageSize, filterQuery) });
        queryClient.setQueryData<RelayLog[]>(logsLiveQueryKey(filterQuery), []);
    }, [pageSize, filterQuery, queryClient]);

    return {
        logs,
        isConnected,
        error,
        listError: logsQuery.error,
        hasMore: !!logsQuery.hasNextPage,
        isLoading: logsQuery.isLoading,
        isLoadingMore: logsQuery.isFetchingNextPage,
        loadMore,
        clear,
    };
}
