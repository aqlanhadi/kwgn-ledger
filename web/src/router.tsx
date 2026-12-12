import { createContext, useCallback, useContext, useEffect, useState, type ComponentProps, type ReactNode, type MouseEvent } from "react";

// A tiny history-API router: the path picks the page, the query string holds
// the page's filters, so every view is a link you can keep.

interface Loc {
  path: string;
  query: URLSearchParams;
}

const Ctx = createContext<{ loc: Loc; go: (to: string, replace?: boolean) => void }>({
  loc: { path: "/", query: new URLSearchParams() },
  go: () => {},
});

function read(): Loc {
  return { path: window.location.pathname, query: new URLSearchParams(window.location.search) };
}

export function Router({ children }: { children: ReactNode }) {
  const [loc, setLoc] = useState<Loc>(read);
  useEffect(() => {
    const on = () => setLoc(read());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  const go = useCallback((to: string, replace = false) => {
    if (replace) window.history.replaceState(null, "", to);
    else window.history.pushState(null, "", to);
    setLoc(read());
    if (!replace) window.scrollTo(0, 0);
  }, []);
  return <Ctx.Provider value={{ loc, go }}>{children}</Ctx.Provider>;
}

export function useRouter() {
  return useContext(Ctx);
}

// useQueryState binds one query parameter to state.
export function useQuery(): [URLSearchParams, (patch: Record<string, string | null>) => void] {
  const { loc, go } = useRouter();
  const set = useCallback(
    (patch: Record<string, string | null>) => {
      const q = new URLSearchParams(window.location.search);
      for (const [k, v] of Object.entries(patch)) {
        if (v === null || v === "") q.delete(k);
        else q.set(k, v);
      }
      const s = q.toString();
      go(window.location.pathname + (s ? "?" + s : ""), true);
    },
    [go],
  );
  return [loc.query, set];
}

export function Link({ to, children, className, onClick, ...rest }: Omit<ComponentProps<"a">, "href"> & { to: string }) {
  const { go } = useRouter();
  const click = (e: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e);
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    go(to);
  };
  return (
    <a {...rest} href={to} onClick={click} className={className}>
      {children}
    </a>
  );
}
