import { useId } from 'react';

export interface GhostLinkLogoProps {
  size?: 'sm' | 'md' | 'lg';
  className?: string;
  decorative?: boolean;
}

const SIZE_PX: Record<NonNullable<GhostLinkLogoProps['size']>, number> = {
  sm: 28,
  md: 32,
  lg: 44,
};

/**
 * Pure vector GhostLink neural-shell emblem with collision-free SVG IDs.
 */
export function GhostLinkLogo({
  size = 'md',
  className,
  decorative = true,
}: GhostLinkLogoProps) {
  const uid = useId().replace(/:/g, '');
  const px = SIZE_PX[size];
  const shellGradId = `gl-shell-${uid}`;
  const cyanGradId = `gl-cyan-${uid}`;
  const auraGradId = `gl-aura-${uid}`;

  const a11yProps = decorative
    ? ({ 'aria-hidden': true } as const)
    : ({ role: 'img', 'aria-label': 'GhostLink' } as const);

  const classes = className ? `ghostlink-logo ${className}` : 'ghostlink-logo';

  return (
    <svg
      data-testid="ghostlink-logo"
      className={classes}
      width={px}
      height={px}
      viewBox="0 0 64 64"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      {...a11yProps}
    >
      <defs>
        <linearGradient id={shellGradId} x1="8" y1="6" x2="56" y2="58" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#111C2E" />
          <stop offset="100%" stopColor="#080D16" />
        </linearGradient>
        <linearGradient id={cyanGradId} x1="12" y1="12" x2="52" y2="52" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#22D3EE" />
          <stop offset="50%" stopColor="#00E5FF" />
          <stop offset="100%" stopColor="#06B6D4" />
        </linearGradient>
        <radialGradient id={auraGradId} cx="32" cy="32" r="20" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#00E5FF" stopOpacity="0.34" />
          <stop offset="65%" stopColor="#06B6D4" stopOpacity="0.1" />
          <stop offset="100%" stopColor="#0A0F18" stopOpacity="0" />
        </radialGradient>
      </defs>

      <path
        d="M16 4 H48 L60 16 V48 L48 60 H16 L4 48 V16 Z"
        fill={`url(#${shellGradId})`}
        stroke="#1D3A52"
        strokeWidth="2"
      />
      <path
        d="M18 8 H46 L56 18 V46 L46 56 H18 L8 46 V18 Z"
        stroke="#06B6D4"
        strokeOpacity="0.38"
        strokeWidth="1.2"
      />
      <circle cx="32" cy="32" r="20" fill={`url(#${auraGradId})`} />

      <path
        d="M32 8 V15 M32 49 V56 M8 32 H15 M49 32 H56"
        stroke="#06B6D4"
        strokeOpacity="0.5"
        strokeWidth="1.6"
        strokeLinecap="round"
      />

      <path
        d="M18.5 21.5 A17 17 0 0 1 45.5 21.5"
        stroke={`url(#${cyanGradId})`}
        strokeWidth="2.8"
        strokeLinecap="round"
      />
      <path
        d="M45.5 42.5 A17 17 0 0 1 18.5 42.5"
        stroke={`url(#${cyanGradId})`}
        strokeWidth="2.8"
        strokeLinecap="round"
      />

      <path
        d="M19 19 L27 27 M45 21 L37 29 M21 45 L29 37 M46 46 L37 37"
        stroke="#22D3EE"
        strokeOpacity="0.85"
        strokeWidth="2"
        strokeLinecap="round"
      />

      <circle cx="18" cy="18" r="3" fill="#0A0F18" stroke="#00E5FF" strokeWidth="2" />
      <circle cx="46" cy="20" r="3" fill="#0A0F18" stroke="#06B6D4" strokeWidth="2" />
      <circle cx="20" cy="46" r="3" fill="#0A0F18" stroke="#06B6D4" strokeWidth="2" />
      <rect x="44" y="44" width="5" height="5" rx="1" fill="#0A0F18" stroke="#22D3EE" strokeWidth="1.8" />

      <path
        d="M32 23 L41 32 L32 41 L23 32 Z"
        fill="#0D1928"
        stroke="#00E5FF"
        strokeWidth="2.4"
        strokeLinejoin="round"
      />
      <circle cx="32" cy="32" r="3.4" fill="#00E5FF" />
      <circle cx="32" cy="32" r="1.4" fill="#E6FCFF" />
    </svg>
  );
}
