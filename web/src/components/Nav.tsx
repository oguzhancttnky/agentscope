import { Link, useLocation } from "react-router-dom";

export function Nav() {
  const loc = useLocation();
  return (
    <header className="border-b border-zinc-800 px-4 py-2 flex items-center gap-6">
      <Link to="/" className="font-bold text-zinc-100 flex items-center gap-2">
        <span className="text-base">🎬</span>
        <span className="text-sm tracking-tight">AgentScope</span>
      </Link>
      <span className="text-zinc-600 text-xs">
        {loc.pathname === "/" ? "sessions" : loc.pathname}
      </span>
    </header>
  );
}
