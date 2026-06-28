import { NavLink, useParams } from "react-router-dom";

const tabs = [
  { label: "Timeline", path: "" },
  { label: "Diffs", path: "/diffs" },
  { label: "Commands", path: "/commands" },
  { label: "Risks", path: "/risks" },
  { label: "Replay", path: "/replay" },
];

export function SessionTabs() {
  const { id } = useParams<{ id: string }>();
  return (
    <div className="flex gap-1 border-b border-zinc-800 mb-4">
      {tabs.map((t) => (
        <NavLink
          key={t.path}
          to={`/s/${id}${t.path}`}
          end={t.path === ""}
          className={({ isActive }) =>
            `px-3 py-1.5 text-xs rounded-t border-b-2 ${
              isActive
                ? "border-blue-500 text-blue-400"
                : "border-transparent text-zinc-500 hover:text-zinc-300"
            }`
          }
        >
          {t.label}
        </NavLink>
      ))}
    </div>
  );
}
