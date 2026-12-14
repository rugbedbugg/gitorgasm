import { describe, expect, it } from 'vitest';

import { urlBase64ToUint8Array } from '../push';

describe('urlBase64ToUint8Array', () => {
  it('decodes an unpadded base64url VAPID key to its 65 raw bytes', () => {
    // RFC 8291 section 5 sender public key.
    const key =
      'BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8';
    const bytes = urlBase64ToUint8Array(key);
    expect(bytes).toHaveLength(65);
    expect(bytes[0]).toBe(0x04);
    expect(Array.from(bytes)).toEqual(Array.from(Buffer.from(key, 'base64url')));
  });
});
