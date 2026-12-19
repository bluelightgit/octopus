'use client';

import { useLocale, useTranslations } from 'next-intl';
import { GroupMode } from '@/api/endpoints/group';
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger } from '@/components/ui/select';
import { cn } from '@/lib/utils';
import { MODE_LABELS } from './utils';

const common = [GroupMode.RoundRobin, GroupMode.Random, GroupMode.Failover, GroupMode.Weighted];
const dynamic = (Object.keys(MODE_LABELS).map(Number) as GroupMode[]).filter(m => !common.includes(m));

interface ModePickerProps {
    value: GroupMode;
    onChange: (mode: GroupMode) => void;
    disabled?: boolean;
    className?: string;
}

export function ModePicker({ value, onChange, disabled, className }: ModePickerProps) {
    const t = useTranslations('group.mode');
    const english = useLocale() === 'en';
    const advanced = dynamic.includes(value);
    const label = (mode: GroupMode) => t(MODE_LABELS[mode]);

    return (
        <div className={cn('@container/modes shrink-0', className)}>
            <div className="flex h-6 gap-1 text-xs">
                {common.map(mode => (
                    <button
                        key={mode}
                        type="button"
                        aria-pressed={value === mode}
                        disabled={disabled}
                        onClick={() => onChange(mode)}
                        className={cn(
                            'hidden whitespace-nowrap rounded-lg transition-colors',
                            advanced ? 'flex-auto px-1' : 'flex-1',
                            english ? '@min-[28rem]/modes:block' : '@min-[18rem]/modes:block',
                            value === mode ? 'bg-primary text-primary-foreground' : 'bg-muted hover:bg-muted/80',
                        )}
                    >
                        {label(mode)}
                    </button>
                ))}
                <Select value={String(value)} disabled={disabled} onValueChange={v => onChange(Number(v))}>
                    <SelectTrigger
                        size="sm"
                        aria-label={t('picker') + ' · ' + label(value)}
                        className={cn(
                            'data-[size=sm]:h-6 flex-1 rounded-lg px-2 py-0 gap-1 border-none shadow-none text-xs bg-muted hover:bg-muted/80',
                            english ? '@min-[28rem]/modes:flex-none' : '@min-[18rem]/modes:flex-none',
                            advanced && 'gap-0.5 bg-primary px-1.5 text-primary-foreground hover:bg-primary/90 [&_svg]:size-3.5 [&_svg]:text-current',
                        )}
                    >
                        <span className={cn(english ? '@min-[28rem]/modes:hidden' : '@min-[18rem]/modes:hidden')}>{t('picker')}</span>
                        <span className={cn('ml-auto', !advanced && (english ? '@min-[28rem]/modes:hidden' : '@min-[18rem]/modes:hidden'))}>
                            {label(value)}
                        </span>
                    </SelectTrigger>
                    <SelectContent align="end" className="w-48 rounded-xl" collisionPadding={8}>
                        {([['basic', common], ['dynamic', dynamic]] as const).map(([key, modes]) => (
                            <SelectGroup key={key}>
                                {key === 'dynamic' && <SelectSeparator />}
                                <SelectLabel>{t(key)}</SelectLabel>
                                {modes.map(m => (
                                    <SelectItem key={m} value={String(m)} className="rounded-lg">{label(m)}</SelectItem>
                                ))}
                            </SelectGroup>
                        ))}
                    </SelectContent>
                </Select>
            </div>
        </div>
    );
}
