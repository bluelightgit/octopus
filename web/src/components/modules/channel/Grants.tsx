'use client';

import { useId, useState, type FormEvent } from 'react';
import { KeyRound, Plus, Trash2 } from 'lucide-react';
import { useTranslations } from 'next-intl';
import type { Channel } from '@/api/endpoints/channel';
import { channelGrantLabel, channelGrantProtocols, useChannelGrants, useCreateChannelGrant, useDeleteChannelGrant } from '@/api/endpoints/channel-grant';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { toast } from '@/components/common/Toast';

export function ChannelGrants({ channel }: { channel: Channel }) {
    const t = useTranslations('channel.grants');
    const labelId = useId();
    const { data, isPending, isError } = useChannelGrants();
    const create = useCreateChannelGrant();
    const remove = useDeleteChannelGrant();
    const [modelName, setModelName] = useState('');
    const [keyID, setKeyID] = useState('');
    const [protocol, setProtocol] = useState(String(channel.type));
    const [confirmID, setConfirmID] = useState<number>();
    const grants = data?.filter((grant) => grant.channel_id === channel.id) ?? [];
    const keys = channel.keys ?? [];
    const pending = create.isPending || remove.isPending;

    function addGrant(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const name = modelName.trim();
        if (!keyID || !name) return;
        create.mutate({ channel_id: channel.id, channel_key_id: Number(keyID), model_name: name, outbound_type: Number(protocol) }, {
            onSuccess: () => setModelName(''),
            onError: (error) => toast.error(error.message),
        });
    }

    return (
        <section className="space-y-3" aria-labelledby={`${labelId}-title`}>
            <h4 id={`${labelId}-title`} className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                <KeyRound className="size-3.5" />{t('title')}
            </h4>
            {isPending && <p className="text-sm text-muted-foreground">{t('loading')}</p>}
            {isError && <p role="alert" className="text-sm text-destructive">{t('loadFailed')}</p>}
            {grants.length > 0 && (
                <ul className="divide-y rounded-xl border bg-card">
                    {grants.map((grant) => (
                        <li key={grant.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                            <div className="min-w-0">
                                <p className="break-all text-sm font-medium">{grant.model_name}</p>
                                <p className="text-xs text-muted-foreground">{channelGrantLabel(grant)}{grant.available ? '' : ` · ${t('unavailable')}`}</p>
                            </div>
                            {confirmID === grant.id ? (
                                <div className="flex flex-wrap items-center gap-2">
                                    <span className="text-xs text-muted-foreground">{t('removeHint')}</span>
                                    <Button type="button" size="sm" variant="ghost" onClick={() => setConfirmID(undefined)}>{t('cancel')}</Button>
                                    <Button type="button" size="sm" variant="destructive" disabled={pending} onClick={() => remove.mutate(grant.id, { onSuccess: () => setConfirmID(undefined), onError: (error) => toast.error(error.message) })}>{t('remove')}</Button>
                                </div>
                            ) : (
                                <Button type="button" size="icon" variant="ghost" aria-label={t('remove')} disabled={pending} onClick={() => setConfirmID(grant.id)}><Trash2 className="size-4" /></Button>
                            )}
                        </li>
                    ))}
                </ul>
            )}
            {keys.length === 0 ? <p className="text-sm text-muted-foreground">{t('saveKey')}</p> : (
                <form onSubmit={addGrant} className="grid grid-cols-1 gap-2 rounded-xl border bg-card p-3 sm:grid-cols-2">
                    <label className="space-y-1 text-xs font-medium sm:col-span-2">
                        <span>{t('model')}</span>
                        <Input value={modelName} onChange={(event) => setModelName(event.target.value)} maxLength={255} required />
                    </label>
                    <label className="space-y-1 text-xs font-medium">
                        <span>{t('key')}</span>
                        <select className="block h-9 w-full rounded-md border bg-background px-2 text-sm" value={keyID} onChange={(event) => setKeyID(event.target.value)} required>
                            <option value="">{t('chooseKey')}</option>
                            {keys.map((key) => <option key={key.id} value={key.id}>{key.remark || `Key #${key.id}`}</option>)}
                        </select>
                    </label>
                    <label className="space-y-1 text-xs font-medium">
                        <span>{t('protocol')}</span>
                        <select className="block h-9 w-full rounded-md border bg-background px-2 text-sm" value={protocol} onChange={(event) => setProtocol(event.target.value)}>
                            {channelGrantProtocols.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
                        </select>
                    </label>
                    <Button type="submit" size="sm" className="sm:col-span-2 sm:justify-self-start" disabled={pending || !keyID || !modelName.trim()}><Plus className="size-4" />{t('add')}</Button>
                </form>
            )}
        </section>
    );
}
