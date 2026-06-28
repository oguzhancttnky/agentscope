import { createPatch } from "diff";

interface Props {
  path: string;
  before: string;
  after: string;
}

export function DiffViewer({ path, before, after }: Props) {
  const patch = createPatch(path, before, after, "", "", { context: 4 });
  const lines = patch.split("\n").slice(4); // skip diff header lines

  return (
    <div className="overflow-x-auto text-xs leading-5">
      <pre className="p-0">
        {lines.map((line, i) => {
          let cls = "text-zinc-500";
          if (line.startsWith("+")) cls = "diff-added";
          else if (line.startsWith("-")) cls = "diff-removed";
          else if (line.startsWith("@@")) cls = "diff-hunk";
          else cls = "text-zinc-400";
          return (
            <div key={i} className={cls}>
              {line || "​"}
            </div>
          );
        })}
      </pre>
    </div>
  );
}
