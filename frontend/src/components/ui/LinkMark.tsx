interface LinkMarkProps {
  className?: string;
}

export default function LinkMark({ className }: LinkMarkProps) {
  return (
    <svg className={className} viewBox="0 0 32 32" fill="none" aria-hidden="true">
      <g transform="rotate(-45 16 16)" stroke="currentColor" strokeWidth="3">
        <rect x="1.5" y="11" width="16.5" height="10" rx="5" />
        <rect x="14" y="11" width="16.5" height="10" rx="5" />
      </g>
    </svg>
  );
}
