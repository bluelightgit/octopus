'use client';

import { useMemo, useState, useEffect } from 'react';
import { Check, Clock, Copy, Cpu, Zap, AlertCircle, ArrowDownToLine, ArrowUpFromLine, Download, DollarSign, ArrowRight, ArrowDown, Send, MessageSquare, Loader2, RotateCw, ChevronDown, ChevronUp, Pin, KeyRound, Ellipsis } from 'lucide-react';
import { useCopyToClipboard } from '@uidotdev/usehooks';
import { useTranslations } from 'next-intl';
import { motion, AnimatePresence } from 'motion/react';
import JsonView from '@uiw/react-json-view';
import { githubDarkTheme } from '@uiw/react-json-view/githubDark';
import { githubLightTheme } from '@uiw/react-json-view/githubLight';
import { useTheme } from 'next-themes';
import { fetchRelayLogBody, type RelayLog, type RelayLogBodyKind, type ChannelAttempt, type LogFilters } from '@/api/endpoints/log';
import { getModelIcon } from '@/lib/model-icons';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { CopyIconButton } from '@/components/common/CopyButton';
import { toast } from '@/components/common/Toast';
import {
    MorphingDialog,
    MorphingDialogTrigger,
    MorphingDialogContainer,
    MorphingDialogContent,
    MorphingDialogClose,
    MorphingDialogTitle,
    MorphingDialogDescription,
    useMorphingDialog,
} from '@/components/ui/morphing-dialog';
import { Tooltip, TooltipContent, TooltipTrigger, TooltipProvider } from '@/components/animate-ui/components/animate/tooltip';

function formatTime(timestamp: number): string {
    const date = new Date(timestamp * 1000);
    return date.toLocaleString('zh-CN', {
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
    });
}

function formatDuration(ms: number): string {
    if (ms < 1000) return `${ms}ms`;
    return `${(ms / 1000).toFixed(2)}s`;
}

function formatOptionalDuration(ms: number | undefined, fallback: string): string {
    if (ms === undefined || ms < 0) return fallback;
    return formatDuration(ms);
}

interface RetryBadgeWithTooltipProps {
    channelName: string;
    brandColor: string;
    attempts: ChannelAttempt[];
}

function RetryBadgeWithTooltip({ channelName, brandColor, attempts }: RetryBadgeWithTooltipProps) {
    const t = useTranslations('log.card');

    return (
        <Tooltip>
            <TooltipTrigger asChild>
                <Badge
                    variant="secondary"
                    className="shrink-0 text-xs px-1.5 py-0 cursor-help"
                    style={{ backgroundColor: `${brandColor}15`, color: brandColor }}
                >
                    <RotateCw className="size-3 mr-1 opacity-80" />
                    {channelName}
                </Badge>
            </TooltipTrigger>
            <TooltipContent className="border bg-card p-2 min-w-[280px] shadow-sm rounded-3xl flex flex-col gap-1">
                {attempts.map((attempt, idx) => (
                    <div key={idx} className="flex flex-col w-full">
                        <div className="flex items-center gap-2 rounded-md px-2 py-1.5 hover:bg-muted/50 transition-colors">
                            <Badge
                                className={cn(
                                    "h-5 shrink-0 px-1.5 text-[10px] font-bold uppercase shadow-none border-0",
                                    attempt.status === 'success'
                                        ? "bg-primary/15 text-primary"
                                        : "bg-destructive/15 text-destructive"
                                )}
                            >
                                {attempt.status === 'success' ? t('success') : t('failed')}
                            </Badge>
                            <div className="flex min-w-0 flex-col flex-1">
                                <span className="truncate text-xs font-semibold text-foreground">
                                    {attempt.channel_name}
                                </span>
                                <span className="text-[10px] text-muted-foreground">
                                    {attempt.model_name} • {formatDuration(attempt.duration)}
                                </span>
                            </div>
                        </div>
                        {
                            idx < attempts.length - 1 && (
                                <div className="flex justify-center py-0.5">
                                    <ArrowDown className="size-3 text-muted-foreground/30" />
                                </div>
                            )
                        }
                    </div>
                ))}
            </TooltipContent>
        </Tooltip >
    );
}

function RelayBodyActions({
    log,
    kind,
}: {
    log: RelayLog;
    kind: RelayLogBodyKind;
}) {
    const t = useTranslations('log.card');
    const [isBusy, setIsBusy] = useState(false);
    const [copied, setCopied] = useState(false);
    const [, copyToClipboard] = useCopyToClipboard();

    const content = kind === 'request' ? log.request_content : log.response_content;
    const size = kind === 'request' ? log.request_body_size : log.response_body_size;
    const available = Boolean(content) || Boolean(size && size > 0);
    const ref = kind === 'request' ? log.request_body_ref : log.response_body_ref;
    const downloadAvailable = log.media_body_summary ? Boolean(ref) : available;

    const handleCopy = async (event: React.MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        if (!available) {
            toast.error(t('bodyUnavailable'));
            return;
        }

        setIsBusy(true);
        try {
            let text = content;
            if (!log.media_body_summary) {
                const response = await fetchRelayLogBody(log.id, kind);
                text = await response.text();
            }
            await copyToClipboard(text);
            setCopied(true);
            toast.success(t(log.media_body_summary ? 'copyMediaSummarySuccess' : 'copyBodySuccess'));
            window.setTimeout(() => setCopied(false), 2000);
        } catch (error) {
            toast.error(t('bodyOperationFailed'), {
                description: error instanceof Error ? error.message : String(error),
            });
        } finally {
            setIsBusy(false);
        }
    };

    const handleDownload = async (event: React.MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        event.stopPropagation();
        if (!downloadAvailable) {
            toast.error(t('bodyUnavailable'));
            return;
        }

        setIsBusy(true);
        try {
            const response = await fetchRelayLogBody(log.id, kind);
            const blob = await response.blob();
            const disposition = response.headers.get('content-disposition');
            const filename = disposition?.match(/filename="([^"]+)"/i)?.[1]
                ?? `octopus-log-${log.id}-${kind}.body`;
            const url = URL.createObjectURL(blob);
            const anchor = document.createElement('a');
            anchor.href = url;
            anchor.download = filename;
            document.body.appendChild(anchor);
            anchor.click();
            anchor.remove();
            URL.revokeObjectURL(url);
        } catch (error) {
            toast.error(t('bodyOperationFailed'), {
                description: error instanceof Error ? error.message : String(error),
            });
        } finally {
            setIsBusy(false);
        }
    };

    const buttonClass = "inline-flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-background hover:text-foreground disabled:pointer-events-none disabled:opacity-40";

    return (
        <div className="flex items-center gap-0.5">
            <button
                type="button"
                onClick={handleCopy}
                disabled={isBusy || !available}
                aria-label={t(log.media_body_summary ? 'copyMediaSummary' : 'copyBody')}
                title={t(log.media_body_summary ? 'copyMediaSummary' : 'copyBody')}
                className={buttonClass}
            >
                {isBusy ? <Loader2 className="size-3.5 animate-spin" /> : copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
            </button>
            {(!log.media_body_summary || downloadAvailable) && (
                <button
                    type="button"
                    onClick={handleDownload}
                    disabled={isBusy || !downloadAvailable}
                    aria-label={t('downloadBody')}
                    title={t('downloadBody')}
                    className={buttonClass}
                >
                    {isBusy ? <Loader2 className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
                </button>
            )}
        </div>
    );
}

function DeferredJsonContent({ content, fallbackText, truncated = false }: { content: string | undefined; fallbackText: string; truncated?: boolean }) {
    const { resolvedTheme } = useTheme();
    const { isOpen } = useMorphingDialog();
    const [shouldRender, setShouldRender] = useState(false);

    const parsed = useMemo(() => {
        if (!content) return { isJson: false, data: null };
        try {
            return { isJson: true, data: JSON.parse(content) };
        } catch {
            return { isJson: false, data: content };
        }
    }, [content]);

    useEffect(() => {
        if (isOpen) {
            const timer = setTimeout(() => setShouldRender(true), 300);
            return () => clearTimeout(timer);
        }
    }, [isOpen]);

    if (!isOpen) {
        if (shouldRender) setShouldRender(false);
        return null;
    }

    if (!content) {
        return (
            <pre className="p-4 text-xs text-muted-foreground whitespace-pre-wrap wrap-break-word leading-relaxed">
                {fallbackText}
            </pre>
        );
    }

    return (
        <AnimatePresence mode="wait">
            {!shouldRender ? (
                <motion.div
                    key="loading"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.15 }}
                    className="p-4 flex items-center justify-center h-full"
                >
                    <Loader2 className="h-5 w-5 text-muted-foreground animate-spin" />
                </motion.div>
            ) : parsed.isJson && !truncated ? (
                <motion.div
                    key="json"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.2 }}
                    className="p-4"
                >
                    <JsonView
                        value={parsed.data as object}
                        style={{
                            ...(resolvedTheme === 'dark' ? githubDarkTheme : githubLightTheme),
                            fontSize: '12px',
                            fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace',
                            backgroundColor: 'transparent',
                        }}
                        displayDataTypes={false}
                        displayObjectSize={false}
                        collapsed={false}
                    />
                </motion.div>
            ) : (
                <motion.pre
                    key="text"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.2 }}
                    className="p-4 text-xs text-muted-foreground whitespace-pre-wrap wrap-break-word font-mono leading-relaxed"
                >
                    {content}
                </motion.pre>
            )}
        </AnimatePresence>
    );
}

function LogSessionDetails({ log, onFilter }: { log: RelayLog; onFilter: (id: string) => void }) {
    const t = useTranslations('log.filters');
    const { setIsOpen } = useMorphingDialog();
    const sessionTraceID = log.session_trace_id;
    if (!sessionTraceID && !log.client_ip) return null;

    return (
        <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
            {log.client_ip && <span>{t('clientIP')} <code>{log.client_ip}</code></span>}
            {sessionTraceID && (
                <div className="flex flex-wrap items-center gap-2">
                    <span>{t('session')} <code>{sessionTraceID}</code></span>
                    <Button size="sm" variant="outline" onClick={() => {
                        setIsOpen(false);
                        onFilter(sessionTraceID);
                    }}>
                        {t('viewSession')}
                    </Button>
                </div>
            )}
        </div>
    );
}

function LogFilterValues({ log, onFilter }: { log: RelayLog; onFilter: (filters: LogFilters) => void }) {
    const t = useTranslations('log.filters');
    const trace = !!(log.client_ip || log.session_trace_id);
    const extra = [
        { value: log.protocol, label: t('protocol'), action: 'filterByProtocol', filter: { protocol: log.protocol } },
        { value: log.outcome, label: t('outcome'), action: 'filterByOutcome', filter: { outcome: log.outcome } },
    ] as const;
    const fields = [
        { value: log.client_ip, label: 'IP', action: 'filterByIP', filter: { client_ip: log.client_ip } },
        { value: log.session_trace_id, label: t('session'), action: 'filterBySession', filter: { session_trace_id: log.session_trace_id } },
    ] as const;

    const actions = extra.map(({ value, label, action, filter }) => value && (
        <button
            key={action}
            type="button"
            aria-label={t(action, { value })}
            title={t(action, { value })}
            onClick={() => onFilter(filter)}
            className="flex min-w-0 items-center gap-1.5 rounded-sm text-xs leading-5 text-muted-foreground hover:text-primary"
        >
            {label}
            <span className="truncate text-foreground/80">
                {action === 'filterByProtocol' ? value.toUpperCase() : t.has('results.' + value) ? t('results.' + value) : value}
            </span>
        </button>
    ));

    return (
        <div className={trace ? 'flex flex-wrap items-start gap-x-4 gap-y-1 pb-3 pl-[4.5rem] pr-4' : undefined}>
            {fields.map(({ value, label, action, filter }) => value && (
                <button
                    key={action}
                    type="button"
                    aria-label={t(action, { value })}
                    title={t(action, { value })}
                    className="group inline-flex max-w-full min-w-0 items-baseline gap-1.5 rounded-sm text-left text-xs leading-5 text-muted-foreground focus-visible:outline-2 focus-visible:outline-ring"
                    onClick={() => onFilter(filter)}
                >
                    <span className="shrink-0">{label}</span>
                    <code className="min-w-0 break-all text-card-foreground/80 group-hover:text-primary group-hover:underline group-focus-visible:text-primary">
                        {value}
                    </code>
                </button>
            ))}
            {(log.protocol || log.outcome) && (
                <>
                    {trace && <div className="hidden min-w-0 flex-1 gap-4 @min-[54rem]/log:flex">{actions}</div>}
                    <Popover>
                        <PopoverTrigger asChild>
                            <button
                                type="button"
                                className={cn(
                                    'absolute left-4 bottom-1 grid h-6 w-10 place-items-center rounded-lg text-muted-foreground hover:bg-muted',
                                    trace && '@min-[54rem]/log:hidden',
                                )}
                                aria-label={t('details')}
                                title={t('details')}
                            >
                                <Ellipsis className="size-4" />
                            </button>
                        </PopoverTrigger>
                        <PopoverContent align="start" collisionPadding={12} className="grid w-fit gap-2 rounded-xl bg-card p-3">
                            {actions}
                        </PopoverContent>
                    </Popover>
                </>
            )}
        </div>
    );
}

export function LogCard({ log, onFilter }: { log: RelayLog; onFilter: (filters: LogFilters) => void }) {
    const t = useTranslations('log.card');
    const { Avatar: ModelAvatar, color: brandColor } = useMemo(
        () => getModelIcon(log.actual_model_name),
        [log.actual_model_name]
    );
    const requestAPIKeyName = useMemo(() => log.request_api_key_name?.trim() ?? '', [log.request_api_key_name]);
    const upstreamEventTypes = useMemo(
        () => (Array.isArray(log.upstream_event_types) ? log.upstream_event_types.filter((value): value is string => !!value?.trim()) : []),
        [log.upstream_event_types]
    );
    const executionTrace = useMemo(
        () => (Array.isArray(log.execution_trace) ? log.execution_trace.filter((value): value is string => !!value?.trim()) : []),
        [log.execution_trace]
    );

    const hasError = !!log.error;
    const hasFilterValues = !!(log.client_ip || log.session_trace_id);
    const hasMultipleAttempts = log.attempts && log.attempts.length > 1;
    const [isDiagnosticExpanded, setIsDiagnosticExpanded] = useState(false);
    const hasStreamDiagnostics =
        log.upstream_first_event_ms !== undefined ||
        log.client_first_write_ms !== undefined ||
        log.upstream_event_count !== undefined ||
        upstreamEventTypes.length > 0 ||
        log.client_chunk_count !== undefined ||
        log.terminal_seen !== undefined ||
        !!log.failure_stage ||
        executionTrace.length > 0;
    const naLabel = t('notAvailable');

    return (
        <TooltipProvider>
            <MorphingDialog>
                <div className={cn("@container/log relative rounded-3xl border bg-card", hasError ? "border-destructive/40" : "border-border")}>
                    <MorphingDialogTrigger className="w-full rounded-3xl text-left focus-visible:outline-2 focus-visible:outline-ring">
                        <div className={cn("p-4 grid grid-cols-[auto_1fr] gap-4", hasError ? "items-start" : "items-center", hasFilterValues && "pb-2")}>
                            <ModelAvatar size={40} />
                            <div className="min-w-0 flex flex-col gap-3">
                                <div className="flex items-center gap-2 min-w-0 text-sm">
                                    <span className="font-semibold text-card-foreground truncate" title={log.request_model_name}>
                                        {log.request_model_name}
                                    </span>
                                    <ArrowRight className="size-3.5 shrink-0 text-muted-foreground/50" />
                                    {hasMultipleAttempts ? (
                                        <RetryBadgeWithTooltip
                                            channelName={log.channel_name}
                                            brandColor={brandColor}
                                            attempts={log.attempts!}
                                        />
                                    ) : (
                                        <Badge
                                            variant="secondary"
                                            className="shrink-0 text-xs px-1.5 py-0"
                                            style={{ backgroundColor: `${brandColor}15`, color: brandColor }}
                                        >
                                            {log.channel_name}
                                        </Badge>
                                    )}
                                    <span className="text-muted-foreground truncate" title={log.actual_model_name}>
                                        {log.actual_model_name}
                                    </span>
                                    {log.attempts?.some(a => a.sticky) && (
                                        <Pin className="size-3.5 shrink-0 text-amber-500" />
                                    )}
                                </div>
                                <div className="grid grid-cols-2 md:grid-cols-7 gap-x-4 gap-y-2 text-xs tabular-nums text-muted-foreground">
                                    <div className="flex items-center gap-1.5">
                                        <Clock className="size-3.5 shrink-0" style={{ color: brandColor }} />
                                        <span>{formatTime(log.time)}</span>
                                    </div>
                                    {requestAPIKeyName && (
                                        <div className="flex items-center gap-1.5">
                                            <KeyRound className="size-3.5 shrink-0 text-orange-500" />
                                            <span className="truncate" title={requestAPIKeyName}>
                                                {requestAPIKeyName}
                                            </span>
                                        </div>
                                    )}
                                    <div className="flex items-center gap-1.5">
                                        <Zap className="size-3.5 shrink-0 text-amber-500" />
                                        <span>{t('firstToken')} {formatDuration(log.ftut)}</span>
                                    </div>
                                    <div className="flex items-center gap-1.5">
                                        <Cpu className="size-3.5 shrink-0 text-blue-500" />
                                        <span>{t('totalTime')} {formatDuration(log.use_time)}</span>
                                    </div>
                                    <div className="flex items-center gap-1.5">
                                        <ArrowDownToLine className="size-3.5 shrink-0 text-green-500" />
                                        <span>{t('input')} {log.input_tokens.toLocaleString()}</span>
                                    </div>
                                    <div className="flex items-center gap-1.5">
                                        <ArrowUpFromLine className="size-3.5 shrink-0 text-purple-500" />
                                        <span>{t('output')} {log.output_tokens.toLocaleString()}</span>
                                    </div>
                                    <div className="flex items-center gap-1.5">
                                        <DollarSign className="size-3.5 shrink-0 text-emerald-500" />
                                        <span className="font-medium text-emerald-600 dark:text-emerald-400">
                                            {t('cost')} {Number(log.cost).toFixed(6)}
                                        </span>
                                    </div>
                                </div>
                                {hasError && (
                                    <div className="p-2.5 rounded-xl bg-destructive/10 border border-destructive/20 overflow-hidden">
                                        <p className="text-xs text-destructive line-clamp-2">{log.error}</p>
                                    </div>
                                )}
                            </div>
                        </div>
                    </MorphingDialogTrigger>
                    {(hasFilterValues || log.protocol || log.outcome) && <LogFilterValues log={log} onFilter={onFilter} />}
                </div>

                <MorphingDialogContainer>
                    <MorphingDialogContent className="relative w-[calc(100vw-2rem)] md:w-[80vw] bg-card text-card-foreground px-6 py-4 rounded-3xl h-[calc(100vh-2rem)] flex flex-col overflow-hidden">
                        <MorphingDialogClose className="top-4 right-5 text-muted-foreground hover:text-foreground transition-colors" />
                        <MorphingDialogTitle className="flex items-center gap-2 mb-3 text-sm">
                            <ModelAvatar size={28} />
                            <span className="font-semibold text-card-foreground">{log.request_model_name}</span>
                            <ArrowRight className="size-3.5 text-muted-foreground/50" />
                            {hasMultipleAttempts ? (
                                <RetryBadgeWithTooltip
                                    channelName={log.channel_name}
                                    brandColor={brandColor}
                                    attempts={log.attempts!}
                                />
                            ) : (
                                <Badge
                                    variant="secondary"
                                    className="text-xs px-1.5 py-0"
                                    style={{ backgroundColor: `${brandColor}15`, color: brandColor }}
                                >
                                    {log.channel_name}
                                </Badge>
                            )}
                            <span className="text-muted-foreground">{log.actual_model_name}</span>
                            {log.attempts?.some(a => a.sticky) && (
                                <Pin className="size-3.5 shrink-0 text-amber-500" />
                            )}
                        </MorphingDialogTitle>

                        <LogSessionDetails log={log} onFilter={(id) => onFilter({ session_trace_id: id })} />

                        <MorphingDialogDescription className="flex-1 min-h-0">
                            <div className="flex flex-col min-h-0 h-full gap-4">
                                {(hasError || hasMultipleAttempts) && (
                                    <div className={cn(
                                        "flex-initial min-h-0 flex flex-col rounded-2xl border overflow-hidden max-h-[40%]",
                                        hasError
                                            ? "bg-destructive/5 border-destructive/20"
                                            : "bg-secondary/30 border-border/50"
                                    )}>
                                        <div
                                            className={cn(
                                                "flex items-center gap-2 px-3 py-2.5 shrink-0 cursor-pointer select-none hover:bg-muted/50 transition-colors",
                                                hasError && "hover:bg-destructive/10"
                                            )}
                                            onClick={() => setIsDiagnosticExpanded(!isDiagnosticExpanded)}
                                        >
                                            {hasError ? (
                                                <AlertCircle className="size-4 text-destructive" />
                                            ) : (
                                                <RotateCw className="size-4 text-muted-foreground" />
                                            )}
                                            <span className={cn(
                                                "text-sm font-medium",
                                                hasError ? "text-destructive" : "text-secondary-foreground"
                                            )}>
                                                {hasError ? t('errorInfo') : t('retryDetails')}
                                            </span>
                                            <div className="ml-auto flex items-center gap-2">
                                                {hasMultipleAttempts && (
                                                    <Badge
                                                        variant="outline"
                                                        className={cn(
                                                            "text-xs border-0",
                                                            hasError
                                                                ? "bg-destructive/10 text-destructive"
                                                                : "bg-secondary text-secondary-foreground"
                                                        )}
                                                    >
                                                        {log.total_attempts || log.attempts!.length} {t('attempts')}
                                                    </Badge>
                                                )}
                                                {isDiagnosticExpanded ? (
                                                    <ChevronUp className="size-4 text-muted-foreground" />
                                                ) : (
                                                    <ChevronDown className="size-4 text-muted-foreground" />
                                                )}
                                            </div>
                                        </div>

                                        <AnimatePresence initial={false}>
                                            {isDiagnosticExpanded && (
                                                <motion.div
                                                    initial={{ height: 0, opacity: 0 }}
                                                    animate={{ height: "auto", opacity: 1 }}
                                                    exit={{ height: 0, opacity: 0 }}
                                                    transition={{ duration: 0.2, ease: "easeInOut" }}
                                                    className="overflow-hidden flex flex-col min-h-0"
                                                >
                                                    <div className="flex-1 overflow-auto p-2.5 md:p-3 flex flex-col gap-4">
                                                        {hasError && (
                                                            <div className="relative pl-1">
                                                                <div className="absolute right-0 top-0">
                                                                    <CopyIconButton
                                                                        text={log.error ?? ''}
                                                                        className="p-1 rounded-md text-destructive/60 hover:text-destructive hover:bg-destructive/10 transition-colors"
                                                                        copyIconClassName="size-4"
                                                                        checkIconClassName="size-4"
                                                                    />
                                                                </div>
                                                                <p className="text-sm text-destructive whitespace-pre-wrap wrap-break-word pr-8 leading-relaxed">
                                                                    {log.error}
                                                                </p>
                                                            </div>
                                                        )}

                                                        {hasMultipleAttempts && (
                                                            <div className="flex flex-col gap-2">
                                                                {log.attempts!.map((attempt, idx) => (
                                                                    <div
                                                                        key={idx}
                                                                        className={cn(
                                                                            "text-xs p-2.5 rounded-xl border transition-colors flex flex-col gap-2",
                                                                            attempt.status === 'success'
                                                                                ? "bg-primary/5 border-primary/20 hover:bg-primary/10"
                                                                                : "bg-destructive/5 border-destructive/20 hover:bg-destructive/10"
                                                                        )}
                                                                    >
                                                                        <div className="flex items-center gap-2">
                                                                            <span className="font-semibold text-foreground">
                                                                                {attempt.channel_name}
                                                                            </span>
                                                                            <span className="text-muted-foreground">
                                                                                ({attempt.model_name})
                                                                            </span>
                                                                            <span className="ml-auto text-muted-foreground tabular-nums font-mono">
                                                                                {formatDuration(attempt.duration)}
                                                                            </span>
                                                                        </div>
                                                                        {attempt.msg && (
                                                                            <div className="text-destructive/90 pl-2 border-l-2 border-destructive/30 text-[11px] leading-relaxed">
                                                                                {attempt.msg}
                                                                            </div>
                                                                        )}
                                                                    </div>
                                                                ))}
                                                            </div>
                                                        )}

                                                        {hasStreamDiagnostics && (
                                                            <div className="rounded-xl border border-border/60 bg-background/60 p-3">
                                                                <div className="mb-2 text-xs font-semibold text-foreground">
                                                                    {t('streamDiagnostics')}
                                                                </div>
                                                                <div className="grid grid-cols-1 md:grid-cols-2 gap-2 text-xs text-muted-foreground">
                                                                    <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 px-2.5 py-2">
                                                                        <span>{t('upstreamFirstEvent')}</span>
                                                                        <span className="font-mono text-foreground">
                                                                            {formatOptionalDuration(log.upstream_first_event_ms, naLabel)}
                                                                        </span>
                                                                    </div>
                                                                    <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 px-2.5 py-2">
                                                                        <span>{t('clientFirstWrite')}</span>
                                                                        <span className="font-mono text-foreground">
                                                                            {formatOptionalDuration(log.client_first_write_ms, naLabel)}
                                                                        </span>
                                                                    </div>
                                                                    <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 px-2.5 py-2">
                                                                        <span>{t('upstreamEvents')}</span>
                                                                        <span className="font-mono text-foreground">
                                                                            {log.upstream_event_count ?? naLabel}
                                                                        </span>
                                                                    </div>
                                                                    <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 px-2.5 py-2">
                                                                        <span>{t('clientChunks')}</span>
                                                                        <span className="font-mono text-foreground">
                                                                            {log.client_chunk_count ?? naLabel}
                                                                        </span>
                                                                    </div>
                                                                    <div className="rounded-lg bg-muted/40 px-2.5 py-2 md:col-span-2">
                                                                        <div className="mb-2 flex items-center justify-between gap-3">
                                                                            <span>{t('upstreamEventTypes')}</span>
                                                                            <span className="font-mono text-foreground">
                                                                                {upstreamEventTypes.length || naLabel}
                                                                            </span>
                                                                        </div>
                                                                        {upstreamEventTypes.length > 0 ? (
                                                                            <div className="flex flex-wrap gap-1.5">
                                                                                {upstreamEventTypes.map((eventType, index) => (
                                                                                    <Badge key={`${eventType}-${index}`} variant="secondary" className="rounded-md px-2 py-0.5 font-mono text-[11px]">
                                                                                        {eventType}
                                                                                    </Badge>
                                                                                ))}
                                                                            </div>
                                                                        ) : (
                                                                            <div className="font-mono text-foreground">{naLabel}</div>
                                                                        )}
                                                                    </div>
                                                                    <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 px-2.5 py-2">
                                                                        <span>{t('terminalSeen')}</span>
                                                                        <span className="font-medium text-foreground">
                                                                            {log.terminal_seen === undefined ? naLabel : (log.terminal_seen ? t('yes') : t('no'))}
                                                                        </span>
                                                                    </div>
                                                                    <div className="flex items-center justify-between gap-3 rounded-lg bg-muted/40 px-2.5 py-2">
                                                                        <span>{t('failureStage')}</span>
                                                                        <span className="font-mono text-foreground break-all text-right">
                                                                            {log.failure_stage || naLabel}
                                                                        </span>
                                                                    </div>
                                                                    <div className="rounded-lg bg-muted/40 px-2.5 py-2 md:col-span-2">
                                                                        <div className="mb-2 flex items-center justify-between gap-3">
                                                                            <span>{t('executionTrace')}</span>
                                                                            <span className="font-mono text-foreground">
                                                                                {executionTrace.length || naLabel}
                                                                            </span>
                                                                        </div>
                                                                        {executionTrace.length > 0 ? (
                                                                            <div className="max-h-40 overflow-auto rounded-md bg-background/70 p-2 font-mono text-[11px] text-foreground space-y-1">
                                                                                {executionTrace.map((line, index) => (
                                                                                    <div key={`${index}-${line}`}>{line}</div>
                                                                                ))}
                                                                            </div>
                                                                        ) : (
                                                                            <div className="font-mono text-foreground">{naLabel}</div>
                                                                        )}
                                                                    </div>
                                                                </div>
                                                            </div>
                                                        )}
                                                    </div>
                                                </motion.div>
                                            )}
                                        </AnimatePresence>
                                    </div>
                                )}
                                <div className="flex-1 min-h-0 overflow-hidden">
                                    <div className="grid grid-cols-1 md:grid-cols-2 gap-4 h-full min-h-0">
                                        <div className="flex flex-col rounded-2xl border border-border bg-muted/30 overflow-hidden min-h-0">
                                            <div className="flex items-center gap-2 px-3 md:px-4 py-2.5 md:py-3 border-b border-border bg-muted/50 shrink-0">
                                                <Send className="size-4 text-green-500" />
                                                <span className="text-sm font-medium text-card-foreground">{t(log.media_body_summary ? 'mediaRequestSummary' : 'requestContent')}</span>
                                                <div className="ml-auto flex items-center gap-1">
                                                    {!log.media_body_summary && (log.request_content_truncated || log.request_body_ref) && (
                                                        <Badge variant="outline" className="text-[10px] text-amber-600 dark:text-amber-400">
                                                            {t('bodyPreviewOnly')}
                                                        </Badge>
                                                    )}
                                                    {log.request_body_storage_error && (
                                                        <Badge variant="destructive" className="text-[10px]">
                                                            {t('bodyStorageError')}
                                                        </Badge>
                                                    )}
                                                    <RelayBodyActions log={log} kind="request" />
                                                    <Badge variant="secondary" className="text-xs">
                                                        {log.input_tokens.toLocaleString()} {t('tokens')}
                                                    </Badge>
                                                </div>
                                            </div>
                                            <div className="flex-1 overflow-auto min-h-0">
                                                <DeferredJsonContent
                                                    content={log.request_content}
                                                    fallbackText={t('noRequestContent')}
                                                    truncated={!log.media_body_summary && (!!log.request_content_truncated || !!log.request_body_ref)}
                                                />
                                            </div>
                                        </div>
                                        <div className="flex flex-col rounded-2xl border border-border bg-muted/30 overflow-hidden min-h-0">
                                            <div className="flex items-center gap-2 px-3 md:px-4 py-2.5 md:py-3 border-b border-border bg-muted/50 shrink-0">
                                                <MessageSquare className="size-4 text-purple-500" />
                                                <span className="text-sm font-medium text-card-foreground">{t(log.media_body_summary ? 'mediaResponseSummary' : 'responseContent')}</span>
                                                <div className="ml-auto flex items-center gap-1">
                                                    {!log.media_body_summary && (log.response_content_truncated || log.response_body_ref) && (
                                                        <Badge variant="outline" className="text-[10px] text-amber-600 dark:text-amber-400">
                                                            {t('bodyPreviewOnly')}
                                                        </Badge>
                                                    )}
                                                    {log.response_body_storage_error && (
                                                        <Badge variant="destructive" className="text-[10px]">
                                                            {t('bodyStorageError')}
                                                        </Badge>
                                                    )}
                                                    <RelayBodyActions log={log} kind="response" />
                                                    <Badge variant="secondary" className="text-xs">
                                                        {log.output_tokens.toLocaleString()} {t('tokens')}
                                                    </Badge>
                                                </div>
                                            </div>
                                            <div className="flex-1 overflow-auto min-h-0">
                                                <DeferredJsonContent
                                                    content={log.response_content}
                                                    fallbackText={t('noResponseContent')}
                                                    truncated={!log.media_body_summary && (!!log.response_content_truncated || !!log.response_body_ref)}
                                                />
                                            </div>
                                        </div>
                                    </div>
                                </div>
                            </div>
                        </MorphingDialogDescription>

                        <div className="flex flex-wrap items-center gap-3 md:gap-4 pt-4 mt-auto text-xs text-muted-foreground shrink-0">
                            <div className="flex items-center gap-1.5">
                                <Clock className="size-3.5" style={{ color: brandColor }} />
                                <span className="tabular-nums">{formatTime(log.time)}</span>
                            </div>
                            {requestAPIKeyName && (
                                <div className="flex min-w-0 items-center gap-1.5">
                                    <KeyRound className="size-3.5 shrink-0 text-orange-500" />
                                    <span className="truncate" title={requestAPIKeyName}>
                                        {requestAPIKeyName}
                                    </span>
                                </div>
                            )}
                            <div className="flex items-center gap-1.5">
                                <Zap className="size-3.5 text-amber-500" />
                                <span>{t('firstTokenTime')}: {formatDuration(log.ftut)}</span>
                            </div>
                            <div className="flex items-center gap-1.5">
                                <Cpu className="size-3.5 text-blue-500" />
                                <span>{t('totalTime')}: {formatDuration(log.use_time)}</span>
                            </div>
                            <div className="flex items-center gap-1.5">
                                <DollarSign className="size-3.5 text-emerald-500" />
                                <span className="font-medium text-emerald-600 dark:text-emerald-400">
                                    {t('cost')}: {Number(log.cost).toFixed(6)}
                                </span>
                            </div>
                        </div>
                    </MorphingDialogContent>
                </MorphingDialogContainer>
            </MorphingDialog>
        </TooltipProvider>
    );
}
