import { useEffect } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { ArrowLeft, Sparkles } from 'lucide-react';
import { useMemories } from '@/hooks/useApi';
import { Button } from '@/components/ui/button';
import { EmptyState, GridSkeleton, Page } from '@/components/Page';
import { PhotoBrowser } from '@/components/PhotoBrowser';
import { yearsAgo } from '@/lib/dates';

/** Every year's photos from around today's date, newest year first. */
export function Memories() {
  const { data: memories = [], isLoading } = useMemories();
  const { hash } = useLocation();

  // The strip on the Photos page links to /memories#<year>: scroll to that year.
  useEffect(() => {
    if (hash && memories.length > 0) document.getElementById(hash.slice(1))?.scrollIntoView();
  }, [hash, memories.length]);

  const title = (
    <span className="flex items-center gap-2">
      <Button variant="ghost" size="icon" asChild className="-ml-2 rounded-full">
        <Link to="/" aria-label="Back to photos">
          <ArrowLeft className="h-5 w-5" />
        </Link>
      </Button>
      On this day
    </span>
  );

  return (
    <Page title={title} subtitle="Photos taken around today's date in earlier years">
      {isLoading ? (
        <GridSkeleton />
      ) : memories.length === 0 ? (
        <EmptyState icon={Sparkles} title="No memories today">
          Photos taken around this date in earlier years will show up here.
        </EmptyState>
      ) : (
        <div className="space-y-10">
          {memories.map((m) => (
            <section key={m.year} id={String(m.year)} className="scroll-mt-20">
              <h2 className="mb-3 text-lg font-semibold">
                {yearsAgo(m.years_ago)} <span className="font-normal text-muted-foreground">· {m.year}</span>
              </h2>
              <PhotoBrowser images={m.images} />
            </section>
          ))}
        </div>
      )}
    </Page>
  );
}
