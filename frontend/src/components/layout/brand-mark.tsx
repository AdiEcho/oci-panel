export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" aria-hidden className={className}>
      <rect x="3" y="4" width="18" height="5.5" rx="1.6" fill="currentColor" opacity="0.9" />
      <rect x="3" y="12" width="12.5" height="3.4" rx="1.4" fill="currentColor" opacity="0.55" />
      <rect x="3" y="17.4" width="7" height="3.4" rx="1.4" fill="currentColor" opacity="0.28" />
      <circle cx="18" cy="14.2" r="1.7" fill="currentColor" />
    </svg>
  )
}
