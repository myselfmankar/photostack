import { lazy, Suspense } from 'react';
import { createBrowserRouter } from 'react-router-dom';
import { Layout } from '@/components/Layout';
import { Gallery } from '@/pages/Gallery';
import { Albums } from '@/pages/Albums';
import { AlbumDetail } from '@/pages/AlbumDetail';
import { CustomAlbum } from '@/pages/CustomAlbum';
import { Favorites } from '@/pages/Favorites';
import { Search } from '@/pages/Search';
import { Upload } from '@/pages/Upload';
import { Library } from '@/pages/Library';
import { LibraryIssue } from '@/pages/LibraryIssue';
import { ImageDetail } from '@/pages/ImageDetail';
import { Duplicates } from '@/pages/Duplicates';
import { Memories } from '@/pages/Memories';
import { TripDetail } from '@/pages/TripDetail';

// The map pulls in Leaflet (~300 KB), so it loads only when the Map page is opened.
const MapView = lazy(() => import('@/pages/MapView').then((m) => ({ default: m.MapView })));

export const router = createBrowserRouter([
  {
    path: '/',
    element: <Layout />,
    children: [
      {
        index: true,
        element: <Gallery />,
      },
      {
        path: 'image/:id',
        element: <ImageDetail />,
      },
      {
        path: 'albums',
        element: <Albums />,
      },
      {
        path: 'albums/:year/:month',
        element: <AlbumDetail />,
      },
      {
        path: 'albums/:id',
        element: <CustomAlbum />,
      },
      {
        path: 'trips/:id',
        element: <TripDetail />,
      },
      {
        path: 'memories',
        element: <Memories />,
      },
      {
        path: 'map',
        element: (
          <Suspense fallback={null}>
            <MapView />
          </Suspense>
        ),
      },
      {
        path: 'favorites',
        element: <Favorites />,
      },
      {
        path: 'duplicates',
        element: <Duplicates />,
      },
      {
        path: 'search',
        element: <Search />,
      },
      {
        path: 'upload',
        element: <Upload />,
      },
      {
        path: 'library',
        element: <Library />,
      },
      {
        path: 'library/:issue',
        element: <LibraryIssue />,
      },
    ],
  },
]);
