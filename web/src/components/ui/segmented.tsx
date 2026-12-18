import type { ReactNode } from 'react';
import { RadioGroup } from 'radix-ui';

interface SegmentedProps<Value extends string> {
  label: string;
  value: Value;
  options: readonly (Value | { label: ReactNode; value: Value })[];
  onChange: (value: Value) => void;
  disabled?: boolean;
}

export function Segmented<Value extends string>({ label, value, options, onChange, disabled }: SegmentedProps<Value>) {
  return (
    <RadioGroup.Root className="segmented" aria-label={label} value={value} disabled={disabled}
      onValueChange={(next) => {
        const match = options.find((option) => (typeof option === 'string' ? option : option.value) === next);
        if (match !== undefined) onChange(typeof match === 'string' ? match : match.value);
      }}
    >
      {options.map((option) => {
        const item = typeof option === 'string' ? { label: option, value: option } : option;
        return <RadioGroup.Item key={item.value} value={item.value} className="segmented-option">{item.label}</RadioGroup.Item>;
      })}
    </RadioGroup.Root>
  );
}
