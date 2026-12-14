import { ImageResponse } from 'next/og';

import { MarkTile } from '@/components/brand';

export function GET() {
  return new ImageResponse(<MarkTile size={192} scale={0.69} />, { width: 192, height: 192 });
}
