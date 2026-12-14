import {
  MARK_BODY,
  MARK_EARS,
  MARK_GLYPH_TRANSFORM,
  MARK_HEAD,
  MARK_RING,
  MARK_TAIL,
} from './mark-paths';

export const FUR = '#F4B02A';
export const INK = '#14202E';

const glyph = [
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">',
  `<g fill="${INK}" transform="${MARK_GLYPH_TRANSFORM}">`,
  ...MARK_EARS.map(d => `<path d="${d}"/>`),
  `<path fill-rule="evenodd" d="${MARK_HEAD}"/>`,
  `<path d="${MARK_BODY}"/></g>`,
  `<g fill="none" stroke="${INK}" stroke-linecap="round" transform="${MARK_GLYPH_TRANSFORM}">`,
  `<path d="${MARK_TAIL}" stroke-width="2.4"/>`,
  `<circle cx="${MARK_RING.cx}" cy="${MARK_RING.cy}" r="${MARK_RING.r}" stroke-width="2.2"/></g>`,
  '</svg>',
].join('');

// The cat glyph as an SVG data URI, for ImageResponse icons that cannot render React SVG trees.
export function markDataUri(): string {
  return `data:image/svg+xml;base64,${Buffer.from(glyph).toString('base64')}`;
}

// A marigold square with the cat at `scale` of the side; the maskable icon keeps it in the safe zone.
export function MarkTile({ size, scale }: { size: number; scale: number }) {
  const side = Math.round(size * scale);
  return (
    <div
      style={{
        width: '100%',
        height: '100%',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        background: FUR,
      }}
    >
      {/* eslint-disable-next-line @next/next/no-img-element -- ImageResponse renders plain img only */}
      <img src={markDataUri()} width={side} height={side} alt="" />
    </div>
  );
}
