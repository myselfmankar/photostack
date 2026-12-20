import { format, isSameDay, isSameMonth, isSameYear, parseISO } from 'date-fns';
import { Trip } from '@/types';

/** "Mar 10, 2023", "Mar 10 – 12, 2023", "Mar 30 – Apr 2, 2023" or "Dec 30, 2023 – Jan 2, 2024". */
export function tripDates(trip: Pick<Trip, 'start' | 'end'>): string {
  const start = parseISO(trip.start);
  const end = parseISO(trip.end);
  if (isSameDay(start, end)) return format(start, 'MMM d, yyyy');
  if (isSameMonth(start, end)) return `${format(start, 'MMM d')} – ${format(end, 'd, yyyy')}`;
  if (isSameYear(start, end)) return `${format(start, 'MMM d')} – ${format(end, 'MMM d, yyyy')}`;
  return `${format(start, 'MMM d, yyyy')} – ${format(end, 'MMM d, yyyy')}`;
}

/** "1 year ago", "3 years ago". */
export const yearsAgo = (n: number) => (n === 1 ? '1 year ago' : `${n} years ago`);
