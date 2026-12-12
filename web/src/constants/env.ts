// Next.js inlines NODE_ENV at build time, so this is a constant in each bundle.
export const IS_DEVELOPMENT = process.env.NODE_ENV === 'development';
