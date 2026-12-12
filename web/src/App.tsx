import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowRightLeft,
  CircleCheck,
  CircleAlert,
  Clock3,
  FileUp,
  FolderTree,
  Inbox,
  History as HistoryIcon,
  LayoutDashboard,
  ListFilter,
  LogOut,
  Monitor,
  Moon,
  ScrollText,
  ShieldCheck,
  Store,
  Sun,
  Repeat,
    type LucideIcon,
} from "lucide-react";
import { api, authEvents } from "./api";
import { Link, useRouter } from "./router";
import { redirect } from "./redirects";
import { OverviewPage } from "./pages/Overview";
import { HistoryPage } from "./pages/History";
import { Rows } from "./pages/Rows";
import { Payees } from "./pages/Payees";
import { Categories } from "./pages/Categories";
import { Rules } from "./pages/Rules";
import { Review } from "./pages/Review";
import { Checks } from "./pages/Checks";
import { Import } from "./pages/Import";
import { Pending } from "./pages/Pending";
import { Flow } from "./pages/Flow";
import { BillsPage } from "./pages/Bills";
import { ErrorNote, Page, Spinner } from "./components/kit";
import { rm } from "./format";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { TooltipProvider } from "@/components/ui/tooltip";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from "@/components/ui/sidebar";
import { cn } from "@/lib/utils";

// The frame around every page: the sidebar (a drawer on a phone), a slim top bar that always says whether the books
// check out, and the page. The sidebar follows the story: Today, Spending, Bills, History, Rows; then what needs you;
// then how we know.

interface NavItem {
  to: string;
  label: string;
  icon: LucideIcon;
  badge?: (s: Status) => ReactNode;
}

const groups: { label?: string; items: NavItem[] }[] = [
  {
    items: [
      { to: "/", label: "Today", icon: LayoutDashboard },
      { to: "/spending", label: "Spending", icon: ArrowRightLeft },
      { to: "/bills", label: "Bills", icon: Repeat },
      { to: "/history", label: "History", icon: HistoryIcon },
      { to: "/rows", label: "Rows", icon: ScrollText },
    ],
  },
  {
    label: "Needs you",
    items: [
      { to: "/review", label: "Review", icon: Inbox, badge: (s) => (s.review ? s.review.toLocaleString() : null) },
      { to: "/payees", label: "Payees", icon: Store },
      { to: "/categories", label: "Categories", icon: FolderTree },
      { to: "/rules", label: "Rules", icon: ListFilter },
    ],
  },
  {
    label: "How we know",
    items: [
      {
        to: "/checks",
        label: "How we know",
        icon: ShieldCheck,
        badge: (s) => (s.failed ? <span className="text-negative-ink">{s.failed === 1 ? "1 doesn't agree" : `${s.failed} don't agree`}</span> : null),
      },
      { to: "/pending", label: "Not on a statement yet", icon: Clock3, badge: (s) => (s.waiting ? s.waiting.toLocaleString() : null) },
      { to: "/import", label: "Import", icon: FileUp },
    ],
  },
];

const allItems = groups.flatMap((g) => g.items);
const isOn = (to: string, path: string) => (to === "/" ? path === "/" : path.startsWith(to));

// ── Status: the books' health, shared by the frame and any page that changes it ──────────────────────────────

export interface Status {
  passed: number;
  failed: number;
  warned: number;
  review: number;
  waiting: number;
  rebuilt_at: string;
  balances?: Balances;
}

/// What the bank last showed (internal/glance ObservedNow): cash accounts and cards, summed in the sidebar.
interface Balances {
  have: number;
  owe: number;
  as_of?: string;
  accounts: { account: string; name: string; account_type: string; sen: number; as_of: string; from_statement?: boolean }[];
}

const StatusCtx = createContext<{ status: Status | null; refresh: () => void }>({ status: null, refresh: () => {} });
export const useStatus = () => useContext(StatusCtx);

function StatusProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<Status | null>(null);
  const last = useRef(0);
  const refresh = useCallback(() => {
    last.current = Date.now();
    api.get<Status>("/api/status").then(setStatus).catch(() => {});
  }, []);
  const { loc } = useRouter();
  // Again when a page opens, at most every 20 seconds: the checks take a moment on the hub.
  useEffect(() => {
    if (Date.now() - last.current > 20_000) refresh();
  }, [loc.path, refresh]);
  return <StatusCtx.Provider value={{ status, refresh }}>{children}</StatusCtx.Provider>;
}

// ── Light, dark or the system's ───────────────────────────────────────────────────────────────────────────────

type ThemeChoice = "light" | "dark" | "system";

function useTheme(): [ThemeChoice, (t: ThemeChoice) => void] {
  const [choice, setChoice] = useState<ThemeChoice>(() => {
    try {
      const t = localStorage.getItem("kwgn-theme");
      return t === "light" || t === "dark" ? t : "system";
    } catch {
      return "system";
    }
  });
  useEffect(() => {
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const apply = () => {
      const dark = choice === "dark" || (choice === "system" && mq.matches);
      document.documentElement.classList.toggle("dark", dark);
    };
    apply();
    try {
      if (choice === "system") localStorage.removeItem("kwgn-theme");
      else localStorage.setItem("kwgn-theme", choice);
    } catch {
      // A private window: the choice lasts until the tab closes.
    }
    mq.addEventListener("change", apply);
    return () => mq.removeEventListener("change", apply);
  }, [choice]);
  return [choice, setChoice];
}

function ThemeSwitch() {
  const [choice, setChoice] = useTheme();
  const opts: { v: ThemeChoice; icon: LucideIcon; label: string }[] = [
    { v: "light", icon: Sun, label: "Light" },
    { v: "system", icon: Monitor, label: "Same as this device" },
    { v: "dark", icon: Moon, label: "Dark" },
  ];
  return (
    <div className="flex w-fit items-center gap-0.5 rounded-full border bg-card p-0.5 group-data-[collapsible=icon]:hidden" role="radiogroup" aria-label="Appearance">
      {opts.map((o) => (
        <button
          key={o.v}
          role="radio"
          aria-checked={choice === o.v}
          title={o.label}
          onClick={() => setChoice(o.v)}
          className={cn(
            "flex size-7 items-center justify-center rounded-full text-muted-foreground transition-colors hover:text-foreground",
            choice === o.v && "bg-muted text-foreground",
          )}
        >
          <o.icon className="size-3.5" />
        </button>
      ))}
    </div>
  );
}

// ── The frame ───────────────────────────────────────────────────────────────────────────────────────────────

export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-baseline gap-1.5 leading-none", className)}>
      <span className="font-brand text-[22px] text-foreground">kwgn</span>
      <span className="font-serif text-[15px] text-muted-foreground italic" style={{ fontVariationSettings: '"SOFT" 100, "WONK" 0' }}>
        ledger
      </span>
    </span>
  );
}

function AppSidebar({ status, onSignOut }: { status: Status | null; onSignOut?: () => void }) {
  const { loc } = useRouter();
  const { setOpenMobile, isMobile } = useSidebar();
  return (
    <Sidebar collapsible="icon" variant="sidebar">
      <SidebarHeader className="px-3 pt-4 pb-2">
        <Link to="/" className="flex h-8 items-center px-1.5 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
          <Wordmark className="group-data-[collapsible=icon]:hidden" />
          <span className="hidden font-brand text-[20px] group-data-[collapsible=icon]:inline">k</span>
        </Link>
        {status?.balances && <SidebarBalances b={status.balances} />}
      </SidebarHeader>
      <SidebarContent className="gap-0">
        {groups.map((g, i) => (
          <SidebarGroup key={g.label ?? i} className="py-1.5">
            {g.label && <SidebarGroupLabel className="eyebrow h-7 text-[10.5px]">{g.label}</SidebarGroupLabel>}
            <SidebarGroupContent>
              <SidebarMenu className="gap-0.5">
                {g.items.map((n) => {
                  const on = isOn(n.to, loc.path);
                  const badge = status && n.badge?.(status);
                  return (
                    <SidebarMenuItem key={n.to}>
                      <SidebarMenuButton
                        asChild
                        isActive={on}
                        tooltip={n.label}
                        className={cn(
                          "h-8 rounded-lg text-[13.5px] text-muted-foreground hover:text-foreground",
                          "data-[active=true]:bg-sidebar-accent data-[active=true]:font-medium data-[active=true]:text-foreground data-[active=true]:shadow-[0_0_0_1px_var(--sidebar-border)]",
                        )}
                      >
                        <Link to={n.to} onClick={() => isMobile && setOpenMobile(false)}>
                          <n.icon className={cn("size-4", on && "text-highlight")} />
                          <span>{n.label}</span>
                        </Link>
                      </SidebarMenuButton>
                      {badge && <SidebarMenuBadge className="num text-[11.5px] font-normal text-muted-foreground">{badge}</SidebarMenuBadge>}
                    </SidebarMenuItem>
                  );
                })}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        ))}
      </SidebarContent>
      <SidebarFooter className="gap-3 px-3 pb-4">
        <div className="flex items-center justify-between gap-2">
          <ThemeSwitch />
          {onSignOut && (
            <Button variant="ghost" size="sm" className="text-muted-foreground group-data-[collapsible=icon]:hidden" onClick={onSignOut}>
              <LogOut /> Sign out
            </Button>
          )}
        </div>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}

/// The three layers every row has, as a key at the foot of the sidebar.
// "You have" and "You owe" at a glance, when the sidebar is open: the balances the bank last showed (Maybank2u's
// latest visit, or the last statement for an account it doesn't show). Tap for each account.
function SidebarBalances({ b }: { b: Balances }) {
  const [open, setOpen] = useState(false);
  const kl = (d: Date, o: Intl.DateTimeFormatOptions) => d.toLocaleString("en-MY", { ...o, timeZone: "Asia/Kuala_Lumpur" });
  const when = (d: string) => {
    if (d.length <= 10) return new Date(d + "T00:00:00").toLocaleDateString("en-MY", { day: "numeric", month: "short", year: "numeric" });
    const t = new Date(d);
    const day = (x: Date) => kl(x, { day: "numeric", month: "short" });
    const time = kl(t, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
    return `${day(t) === day(new Date()) ? "today" : day(t)} ${time}`;
  };
  const rows = (type: string) =>
    b.accounts
      .filter((a) => a.account_type === type && (a.sen !== 0 || !a.from_statement))
      .map((a) => (
        <div key={a.account} className="flex justify-between gap-2 text-[11.5px] text-muted-foreground">
          <span className="truncate" title={a.from_statement ? `On the statement of ${when(a.as_of)}` : `Maybank2u, ${when(a.as_of)}`}>
            {a.name.toLowerCase().replace(/^maybank 2 /, "")} ·{a.account.slice(-4)}
          </span>
          <span className="num shrink-0">{rm(a.sen)}</span>
        </div>
      ));
  return (
    <button
      type="button"
      onClick={() => setOpen((o) => !o)}
      aria-expanded={open}
      className="-mx-1 mt-3 rounded-lg border bg-card px-2.5 py-2 text-left group-data-[collapsible=icon]:hidden"
    >
      <div className="flex items-baseline justify-between gap-2">
        <span className="eyebrow text-[10.5px]">You have</span>
        <span className="num font-serif text-[17px]">{rm(b.have)}</span>
      </div>
      {open && <div className="mt-0.5 mb-1.5 space-y-0.5">{rows("cash")}</div>}
      <div className="mt-1 flex items-baseline justify-between gap-2">
        <span className="eyebrow text-[10.5px]">You owe</span>
        <span className="num font-serif text-[17px]">{rm(b.owe)}</span>
      </div>
      {open && <div className="mt-0.5 space-y-0.5">{rows("credit_card")}</div>}
      {b.as_of && (
        <div className="mt-1.5 flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <span className="size-2 shrink-0 rounded-[2px] stripes-provisional" />
          Maybank2u, {when(b.as_of)}
        </div>
      )}
    </button>
  );
}

/// The slim bar above every page: the menu button, where you are, and whether the books check out.
function TopBar({ status }: { status: Status | null }) {
  const { loc } = useRouter();
  const here = allItems.find((n) => isOn(n.to, loc.path));
  return (
    <header className="sticky top-0 z-20 flex h-12 shrink-0 items-center gap-2 border-b bg-background/85 px-3 backdrop-blur-md md:px-4">
      <SidebarTrigger className="-ml-1 rounded-lg text-muted-foreground" />
      <Separator orientation="vertical" className="mr-1 data-[orientation=vertical]:h-4" />
      {/* Borel's box is centred on its baseline but its letters sit above it (ink centre ≈ 0.24em up), so the
          box is centred in the bar and nudged down: that much, plus 2px more, as the tall loop of the k makes the
          word read high when only its measured middle is centred. */}
      <Link to="/" className="flex items-center md:hidden">
        <Wordmark className="translate-y-[6.5px] [&>span:first-child]:text-[19px] [&>span:last-child]:hidden" />
      </Link>
      <span className="hidden truncate text-[13px] text-muted-foreground md:inline">{here?.label ?? ""}</span>
      <div className="ml-auto flex items-center gap-2">
        {status && <HealthChip s={status} />}
      </div>
    </header>
  );
}

/// The line at the top of every page, in words: do the books add up, and does anything need a look. It opens
/// "How we know". A check that fails means two ways of working out one number disagree; one to look at is a warning.
function HealthChip({ s }: { s: Status }) {
  const all = s.passed + s.failed + s.warned;
  const tone = s.failed ? "negative" : s.warned ? "warning" : "positive";
  const Icon = s.failed || s.warned ? CircleAlert : CircleCheck;
  const words = s.failed
    ? s.failed === 1
      ? "1 check doesn't agree"
      : `${s.failed} checks don't agree`
    : s.warned
      ? `Adds up · ${s.warned} to look at`
      : `Adds up to the sen · ${all} checks`;
  const short = s.failed ? `${s.failed} ${s.failed === 1 ? "doesn't" : "don't"} agree` : s.warned ? `${s.warned} to look at` : "Adds up ✓";
  return (
    <Link
      to="/checks"
      className={cn("inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[12px] font-medium whitespace-nowrap", `tint-${tone}`)}
    >
      <Icon className="size-3.5" />
      <span className="max-sm:hidden">{words}</span>
      <span className="sm:hidden">{short}</span>
    </Link>
  );
}

function Pages() {
  const { loc, go } = useRouter();
  // An old address (a bookmark, a link from before) lands on its new page with the same period and filters.
  const moved = redirect(loc.path, loc.query);
  useEffect(() => {
    if (moved) go(moved, true);
  }, [moved, go]);
  if (moved) return null;
  switch (loc.path) {
    case "/":
      return <OverviewPage />;
    case "/history":
      return <HistoryPage />;
    case "/rows":
      return <Rows />;
    case "/pending":
      return <Pending />;
    case "/spending":
      return <Flow />;
    case "/bills":
      return <BillsPage />;
    case "/payees":
      return <Payees />;
    case "/categories":
      return <Categories />;
    case "/rules":
      return <Rules />;
    case "/review":
      return <Review />;
    case "/checks":
      return <Checks />;
    case "/import":
      return <Import />;
    default:
      return (
        <Page>
          <p className="text-muted-foreground">
            Nothing here. <Link to="/" className="link">Go to the overview</Link>
          </p>
        </Page>
      );
  }
}

export function App() {
  const [session, setSession] = useState<{ login_required: boolean; signed_in: boolean } | null>(null);
  useEffect(() => {
    api.get<{ login_required: boolean; signed_in: boolean }>("/api/session").then(setSession);
    const out = () => setSession((s) => (s ? { ...s, signed_in: false } : s));
    authEvents.addEventListener("signed-out", out);
    return () => authEvents.removeEventListener("signed-out", out);
  }, []);
  if (!session) return <Spinner className="py-40" />;
  if (!session.signed_in) return <Login onIn={() => setSession({ ...session, signed_in: true })} />;
  const signOut = session.login_required
    ? () => api.post("/api/logout").then(() => setSession({ ...session, signed_in: false }))
    : undefined;
  return (
    <TooltipProvider delayDuration={300}>
      <StatusProvider>
        <Shell onSignOut={signOut} />
      </StatusProvider>
    </TooltipProvider>
  );
}

function Shell({ onSignOut }: { onSignOut?: () => void }) {
  const { status } = useStatus();
  // The sidebar remembers whether you folded it (shadcn's provider writes the cookie; nothing reads it but us).
  const [open] = useState(() => !document.cookie.split("; ").includes("sidebar_state=false"));
  return (
    <SidebarProvider defaultOpen={open}>
      <AppSidebar status={status} onSignOut={onSignOut} />
      <SidebarInset className="min-w-0">
        <TopBar status={status} />
        <main className="min-w-0 flex-1">
          <Pages />
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}

function Login({ onIn }: { onIn: () => void }) {
  const [pw, setPw] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await api.post("/api/login", { password: pw });
      onIn();
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  return (
    <div className="flex min-h-svh items-center justify-center px-4">
      <form className="w-full max-w-[320px] space-y-4 rounded-xl border bg-card p-6" onSubmit={submit}>
        <Wordmark />
        <Input type="password" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} placeholder="Password" />
        <Button type="submit" className="w-full">
          Sign in
        </Button>
        <ErrorNote error={err} />
      </form>
    </div>
  );
}
