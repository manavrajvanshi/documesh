type KeyValueItem = {
  label: string;
  value: React.ReactNode;
};

type KeyValueGridProps = {
  items: KeyValueItem[];
};

export function KeyValueGrid({ items }: KeyValueGridProps) {
  return (
    <dl className="grid gap-3 sm:grid-cols-2">
      {items.map((item) => (
        <div key={item.label} className="space-y-1">
          <dt className="text-sm font-medium text-muted-foreground">{item.label}</dt>
          <dd className="text-sm font-medium break-all">{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}
