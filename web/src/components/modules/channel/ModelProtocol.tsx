import { useId, useState } from 'react';
import { Pencil, X } from 'lucide-react';
import { useTranslations } from 'next-intl';
import type { Channel } from '@/api/endpoints/channel';
import { channelGrantProtocols, channelGrantProtocolName, channelGrantLabel, followModelProtocol, useChannelGrants, useCreateChannelGrant, useDeleteChannelGrant } from '@/api/endpoints/channel-grant';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { toast } from '@/components/common/Toast';
import { cn } from '@/lib/utils';

type SavedChannel = Pick<Channel, 'id' | 'keys'>;

interface ChannelModelBadgeProps {
    model: string;
    isCustom: boolean;
    channelType: number;
    protocol: number | undefined;
    savedChannel?: SavedChannel;
    onProtocolChange: (protocol: number | undefined) => void;
    onRemove: () => void;
}

export function ChannelModelBadge({ model, isCustom, channelType, protocol, savedChannel, onProtocolChange, onRemove }: ChannelModelBadgeProps) {
    const t = useTranslations('channel.form');
    const protocolId = useId();
    const editLabel = t('modelEditProtocol', { model });
    const effectiveProtocol = channelGrantProtocolName(protocol ?? channelType);
    const actionClass = 'rounded-sm opacity-70 hover:opacity-100 focus:outline-none focus:ring-1 focus:ring-ring';

    return (
        <Badge
            variant={isCustom ? 'default' : 'secondary'}
            className={cn(
                'min-w-0 max-w-full',
                isCustom ? 'bg-primary hover:bg-primary/90' : 'bg-muted hover:bg-muted/80',
                protocol !== undefined && 'ring-1 ring-primary/80 ring-offset-1 ring-offset-background',
                protocol !== undefined && !isCustom && 'bg-primary/15 text-primary hover:bg-primary/20',
            )}
            title={`${model} · ${effectiveProtocol}`}
        >
            <span className="truncate">{model}</span>
            <Popover>
                <PopoverTrigger asChild>
                    <button type="button" aria-label={editLabel} title={editLabel} className={cn(actionClass, 'ml-1 shrink-0')}>
                        <Pencil className="size-3" />
                    </button>
                </PopoverTrigger>
                <PopoverContent align="start" className="max-w-[calc(100vw-2rem)] space-y-2 rounded-xl p-3">
                    <label htmlFor={protocolId} className="block text-xs font-medium">{t('modelProtocol')}</label>
                    <Select value={protocol === undefined ? 'default' : String(protocol)} onValueChange={(value) => onProtocolChange(value === 'default' ? undefined : Number(value))}>
                        <SelectTrigger id={protocolId} size="sm" className="w-full rounded-lg text-xs">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent align="start">
                            <SelectItem value="default">{t('modelDefaultProtocol', { protocol: channelGrantProtocolName(channelType) })}</SelectItem>
                            {channelGrantProtocols.map(([id, label]) => <SelectItem key={id} value={String(id)}>{label}</SelectItem>)}
                        </SelectContent>
                    </Select>
                    {savedChannel && savedChannel.keys.length > 0 && <ModelKeyRoutes model={model} channel={savedChannel} />}
                </PopoverContent>
            </Popover>
            <button type="button" onClick={onRemove} aria-label={t('modelRemove', { model })} className={cn(actionClass, 'shrink-0')}>
                <X className="size-3" />
            </button>
        </Badge>
    );
}

function ModelKeyRoutes({ model, channel }: { model: string; channel: SavedChannel }) {
    const t = useTranslations('channel.grants');
    const grantsQuery = useChannelGrants();
    const create = useCreateChannelGrant();
    const remove = useDeleteChannelGrant();
    const [keyID, setKeyID] = useState(channel.keys.length === 1 ? String(channel.keys[0].id) : '');
    const [protocol, setProtocol] = useState(String(followModelProtocol));
    const [confirmID, setConfirmID] = useState<number>();
    const grants = grantsQuery.data?.filter((grant) => grant.channel_id === channel.id && grant.model_name === model) ?? [];
    const pending = create.isPending || remove.isPending;
    const alreadyExists = grants.some((grant) => grant.channel_key_id === Number(keyID) && grant.outbound_type === Number(protocol));

    return (
        <details className="border-t pt-2 text-xs">
            <summary className="cursor-pointer text-muted-foreground">{t('title')}</summary>
            <div className="mt-2 space-y-2">
                {grantsQuery.isError && <p role="alert" className="text-destructive">{t('loadFailed')}</p>}
                {grants.length > 0 && (
                    <ul className="divide-y rounded-lg border">
                        {grants.map((grant) => (
                            <li key={grant.id} className="space-y-1 px-2 py-1">
                                <div className="flex items-center gap-1">
                                    <span className="min-w-0 flex-1 break-words" title={channelGrantLabel(grant)}>
                                        {channelGrantLabel(grant)}{grant.available ? '' : ` · ${t('unavailable')}`}
                                    </span>
                                    <Button type="button" variant="ghost" size="icon" className="size-6 shrink-0" aria-label={t('remove')} onClick={() => setConfirmID(grant.id)} disabled={pending}>
                                        <X className="size-3" />
                                    </Button>
                                </div>
                                {confirmID === grant.id && (
                                    <div className="space-y-1 text-muted-foreground">
                                        <p>{t('removeHint')}</p>
                                        <div className="flex justify-end gap-1">
                                            <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setConfirmID(undefined)}>{t('cancel')}</Button>
                                            <Button type="button" size="sm" variant="destructive" className="h-7 px-2 text-xs" disabled={pending} onClick={() => remove.mutate(grant.id, { onSuccess: () => setConfirmID(undefined), onError: (error) => toast.error(error.message) })}>{t('remove')}</Button>
                                        </div>
                                    </div>
                                )}
                            </li>
                        ))}
                    </ul>
                )}
                <Select value={keyID} onValueChange={setKeyID}>
                    <SelectTrigger size="sm" className="w-full rounded-lg text-xs" aria-label={t('chooseKey')}>
                        <SelectValue placeholder={t('chooseKey')} />
                    </SelectTrigger>
                    <SelectContent align="start">
                        {channel.keys.map((key) => <SelectItem key={key.id} value={String(key.id)}>{key.remark || `Key #${key.id}`}</SelectItem>)}
                    </SelectContent>
                </Select>
                <Select value={protocol} onValueChange={setProtocol}>
                    <SelectTrigger size="sm" className="w-full rounded-lg text-xs" aria-label={t('protocol')}><SelectValue /></SelectTrigger>
                    <SelectContent align="start">
                        <SelectItem value={String(followModelProtocol)}>{t('followModel')}</SelectItem>
                        {channelGrantProtocols.map(([id, label]) => <SelectItem key={id} value={String(id)}>{label}</SelectItem>)}
                    </SelectContent>
                </Select>
                <Button type="button" variant="outline" size="sm" className="h-7 rounded-lg text-xs" disabled={!keyID || pending || alreadyExists} onClick={() => create.mutate({ channel_id: channel.id, model_name: model, channel_key_id: Number(keyID), outbound_type: Number(protocol) }, { onError: (error) => toast.error(error.message) })}>
                    {t('add')}
                </Button>
            </div>
        </details>
    );
}
