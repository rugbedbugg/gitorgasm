import { ImageResponse } from 'next/og';

import { MarkTile } from '@/components/brand';

// Launchers crop maskable icons to a circle of 80% of the side; 60% keeps the cat inside it.
export function GET() {
  return new ImageResponse(<MarkTile size={512} scale={0.6} />, { width: 512, height: 512 });
}
