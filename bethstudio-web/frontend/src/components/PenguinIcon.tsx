import type { SVGProps } from "react";

/**
 * Pinguim (Tux) no traço dos ícones lucide: 24x24, stroke em currentColor.
 * O lucide-react não tem pinguim; usado no medidor de memória do WSL.
 */
export function PenguinIcon({ size = 24, strokeWidth = 2, ...rest }: SVGProps<SVGSVGElement> & { size?: number }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      {...rest}
    >
      {/* corpo */}
      <path d="M12 2c-2.8 0-4.5 2.2-4.5 5 0 1.6-.6 2.8-1.6 4.2C4.8 12.8 4 14.6 4 16.5 4 19.5 7.6 21 12 21s8-1.5 8-4.5c0-1.9-.8-3.7-1.9-5.3-1-1.4-1.6-2.6-1.6-4.2 0-2.8-1.7-5-4.5-5Z" />
      {/* barriga */}
      <path d="M9.2 12.5c-.8 1.2-1.2 2.5-1.2 3.7 0 2 1.8 3 4 3s4-1 4-3c0-1.2-.4-2.5-1.2-3.7" />
      {/* olhos */}
      <path d="M10.5 6.5h.01" />
      <path d="M13.5 6.5h.01" />
      {/* bico */}
      <path d="m11 9 1 1 1-1" />
      {/* pés */}
      <path d="M7 21.5h3" />
      <path d="M14 21.5h3" />
    </svg>
  );
}
