import { ImageResponse } from 'next/og';

import { MarkTile } from '@/components/brand';

export function GET() {
  return new ImageResponse(<MarkTile size={512} scale={0.69} />, { width: 512, height: 512 });
}
