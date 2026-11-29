// Small stroke icons (24x24 grid, currentColor) so buttons read at a glance.

interface IconProps {
  name: 'replay' | 'pause' | 'play' | 'skip' | 'clear' | 'sun' | 'moon'
}

const PATHS: Record<IconProps['name'], string> = {
  replay: 'M4 12a8 8 0 1 0 2.4-5.7M4 4v4.5h4.5',
  pause: 'M8 5v14M16 5v14',
  play: 'M7 4.5v15l12-7.5z',
  skip: 'M5 5l9 7-9 7zM18 5v14',
  clear: 'M6 6l12 12M18 6 6 18',
  sun: 'M12 4V2M12 22v-2M4 12H2M22 12h-2M5.6 5.6 4.2 4.2M19.8 19.8l-1.4-1.4M5.6 18.4l-1.4 1.4M19.8 4.2l-1.4 1.4M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z',
  moon: 'M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z',
}

export default function Icon({ name }: IconProps) {
  return (
    <svg className="icon" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
      <path d={PATHS[name]} fill={name === 'play' ? 'currentColor' : 'none'} stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}
