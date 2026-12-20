import { Link } from 'react-router-dom';
import { Sparkles } from 'lucide-react';
import { useMemories } from '@/hooks/useApi';
import { yearsAgo } from '@/lib/dates';

/** A strip above the timeline: photos taken around today's date in earlier years. Hidden when there are none. */
export function OnThisDay() {
  const { data: memories = [] } = useMemories();
  if (memories.length === 0) return null;

  return (
    <section className="mb-8">
      <div className="mb-3 flex items-center gap-2">
        <Sparkles className="h-4 w-4 text-primary" />
        <h2 className="text-lg font-semibold">On this day</h2>
      </div>
      <div className="flex gap-3 overflow-x-auto pb-2">
        {memories.map((m) => (
          <Link
            key={m.year}
            to={`/memories#${m.year}`}
            className="group relative h-40 w-32 shrink-0 overflow-hidden rounded-xl bg-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary sm:h-48 sm:w-40"
          >
            <img
              src={m.images[0].thumbnail_url}
              alt=""
              className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105"
            />
            <div className="absolute inset-0 bg-gradient-to-t from-black/70 via-black/0 to-black/0" />
            <div className="absolute bottom-2 left-3 right-3 text-white">
              <p className="text-sm font-semibold">{yearsAgo(m.years_ago)}</p>
              <p className="text-xs text-white/80">
                {m.year} · {m.images.length} photo{m.images.length === 1 ? '' : 's'}
              </p>
            </div>
          </Link>
        ))}
      </div>
    </section>
  );
}
