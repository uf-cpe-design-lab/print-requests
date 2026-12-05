export function duration(seconds: number | undefined): string {
  if (!seconds || seconds <= 0) return '—';
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${Math.max(minutes, 1)} min`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours >= 24) {
    const days = Math.floor(hours / 24);
    return `${days} d ${hours % 24} h`;
  }
  return rest ? `${hours} h ${rest} min` : `${hours} h`;
}

export function grams(value: number | undefined): string {
  if (!value || value <= 0) return '—';
  return value >= 1000 ? `${(value / 1000).toFixed(2)} kg` : `${Math.round(value)} g`;
}

export function bytes(size: number): string {
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(0)} KB`;
  return `${(size / 1024 / 1024).toFixed(1)} MB`;
}

export function dateTime(iso: string): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return '';
  return at.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

export function today(): string {
  const now = new Date();
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/** The badge variant for a request status. */
export function statusVariant(status: string): 'default' | 'secondary' | 'success' | 'warning' | 'info' | 'destructive' | 'outline' {
  switch (status) {
    case 'unconfirmed':
    case 'changes':
      return 'warning';
    case 'submitted':
      return 'secondary';
    case 'approved':
      return 'info';
    case 'printing':
      return 'default';
    case 'ready':
    case 'completed':
      return 'success';
    case 'rejected':
      return 'destructive';
    default:
      return 'outline';
  }
}

/** The badge variant for a part status as a requester reads it. */
export function partVariant(status: string): 'default' | 'secondary' | 'success' | 'warning' | 'info' | 'destructive' | 'outline' {
  switch (status) {
    case 'printed':
      return 'success';
    case 'printing':
      return 'default';
    case 'scheduled':
      return 'info';
    case 'checking':
      return 'warning';
    case 'not printed':
      return 'outline';
    default:
      return 'secondary';
  }
}
