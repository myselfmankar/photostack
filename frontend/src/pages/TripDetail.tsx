import { Link, useParams } from 'react-router-dom';
import { ArrowLeft, Plane } from 'lucide-react';
import { useTrip } from '@/hooks/useApi';
import { Button } from '@/components/ui/button';
import { EmptyState, GridSkeleton, Page } from '@/components/Page';
import { PhotoBrowser } from '@/components/PhotoBrowser';
import { tripDates } from '@/lib/dates';

/** One automatic trip album. Read-only: trips are recomputed from the photos. */
export function TripDetail() {
  const tripId = Number(useParams<{ id: string }>().id);
  const { data: trip, isLoading, isError } = useTrip(tripId);

  if (isLoading) {
    return (
      <Page title=" ">
        <GridSkeleton />
      </Page>
    );
  }
  if (isError || !trip) {
    return (
      <Page>
        <EmptyState icon={Plane} title="Trip not found">
          <Button asChild variant="outline" className="mt-4 rounded-full">
            <Link to="/albums">Back to albums</Link>
          </Button>
        </EmptyState>
      </Page>
    );
  }

  const title = (
    <span className="flex items-center gap-2">
      <Button variant="ghost" size="icon" asChild className="-ml-2 rounded-full">
        <Link to="/albums" aria-label="Back to albums">
          <ArrowLeft className="h-5 w-5" />
        </Link>
      </Button>
      {trip.name}
    </span>
  );
  const subtitle = [tripDates(trip), trip.places.length > 2 && trip.places.join(', '), trip.country, `${trip.image_count} photos`]
    .filter(Boolean)
    .join(' · ');

  return (
    <Page title={title} subtitle={subtitle}>
      <PhotoBrowser images={trip.images ?? []} byDay />
    </Page>
  );
}
