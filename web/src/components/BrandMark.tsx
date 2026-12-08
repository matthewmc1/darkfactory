interface BrandMarkProps {
  compact?: boolean;
}

export function BrandMark({ compact = false }: BrandMarkProps) {
  return (
    <div className="flex items-center gap-2.5 select-none">
      <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-[#d4d1c7] bg-white shadow-[0_1px_1px_rgba(17,17,16,0.04)]">
        <svg
          width="16"
          height="16"
          viewBox="0 0 16 16"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          aria-hidden="true"
        >
          <rect x="1.5" y="1.5" width="5.5" height="5.5" rx="1" fill="#111110" />
          <rect x="9" y="1.5" width="5.5" height="5.5" rx="1" fill="#D9481E" />
          <rect x="1.5" y="9" width="5.5" height="5.5" rx="1" stroke="#111110" strokeWidth="1.4" />
          <rect x="9" y="9" width="5.5" height="5.5" rx="1" fill="#111110" fillOpacity="0.16" />
        </svg>
      </div>
      <div className="leading-none">
        <div className="text-[15px] font-semibold tracking-[-0.03em] text-[#111110]">
          darkfactory
        </div>
        {!compact && (
          <div className="font-mono-code mt-0.5 text-[9.5px] uppercase tracking-[0.12em] text-[#8a877f]">
            Exotherm
          </div>
        )}
      </div>
    </div>
  );
}
