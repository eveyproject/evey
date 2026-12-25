import { useRef, useState, useEffect, useCallback } from "react";
import { useDebounce } from "@/hooks/useDebounce";
import type React from "react";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useAuthStore } from "@evey/store";
import { useUserServiceGetCurrentUser, useUserServiceListProfiles } from "@evey/api";
import { Search, X } from "lucide-react";
import { ICON } from "@/constants/iconSizes";
import { NotificationBell } from "@/features/user/NotificationBell";
import { SearchDropdown } from "@/features/search/SearchDropdown";
import { useRecentSearches } from "@/hooks/useRecentSearches";
import { ProfileSwitcher } from "@/components/layout/ProfileSwitcher";

// leading sits inside the bar, before the search: the phone's menu button
// shares the bar's surface and border instead of floating beside it.
export function TopBar({ leading }: { leading?: React.ReactNode } = {}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { location } = useRouterState();
  const inputRef = useRef<HTMLInputElement>(null);
  const headerRef = useRef<HTMLElement>(null);
  const [searchValue, setSearchValue] = useState("");
  const [dropdownOpen, setDropdownOpen] = useState(false);
  // Search scope: video catalog (movies/series/…) by default, or music. Lifted
  // here so Enter / "view all" navigate to /search with the chosen scope.
  const [searchKind, setSearchKind] = useState<"media" | "music">("media");
  const debouncedSearch = useDebounce(searchValue.trim(), 200);

  // Scroll-driven glass effect: drive directly via DOM data attribute to avoid
  // a React re-render on every scroll frame. CSS rules below pick up [data-scrolled].
  useEffect(() => {
    const main = document.querySelector("main");
    if (!main) return;
    let raf = 0;
    let last = false;
    const handler = () => {
      if (raf) return;
      raf = requestAnimationFrame(() => {
        const next = main.scrollTop > 8;
        if (next !== last && headerRef.current) {
          headerRef.current.dataset.scrolled = next ? "true" : "false";
          last = next;
        }
        raf = 0;
      });
    };
    handler();
    main.addEventListener("scroll", handler, { passive: true });
    return () => {
      main.removeEventListener("scroll", handler);
      cancelAnimationFrame(raf);
    };
  }, []);

  const { data: currentUser } = useUserServiceGetCurrentUser();
  const { data: profilesResp } = useUserServiceListProfiles(currentUser?.id ?? "", { query: { enabled: !!currentUser?.id } });
  const profiles = profilesResp?.profiles ?? [];
  const activeProfileId = useAuthStore((s) => s.profileId);
  const { recents, push: pushRecent, remove: removeRecent, clear: clearRecents } = useRecentSearches();

  const isOnSearch = location.pathname === "/search";

  const navigateToSearch = useCallback((q: string) => {
    const trimmed = q.trim();
    if (trimmed) pushRecent(trimmed);
    setDropdownOpen(false);
    const search: { q?: string; kind?: "music" } = {};
    if (trimmed) search.q = trimmed;
    if (searchKind === "music") search.kind = "music";
    void navigate({ to: "/search", search });
  }, [navigate, pushRecent, searchKind]);

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      navigateToSearch(searchValue);
      inputRef.current?.blur();
    }
    if (e.key === "Escape") {
      setDropdownOpen(false);
      inputRef.current?.blur();
    }
    if (e.key === "ArrowDown" && dropdownOpen) {
      e.preventDefault();
    }
  };

  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "k") {
        e.preventDefault();
        inputRef.current?.focus();
        setDropdownOpen(true);
        return;
      }
      if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const tag = (e.target as HTMLElement)?.tagName;
        if (tag === "INPUT" || tag === "TEXTAREA" || (e.target as HTMLElement)?.isContentEditable) return;
        e.preventDefault();
        inputRef.current?.focus();
        setDropdownOpen(true);
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, []);

  // Close dropdown when navigating away
  useEffect(() => {
    setDropdownOpen(false);
  }, [location.pathname]);

  return (
    <header
      ref={headerRef}
      data-scrolled="false"
      className="evey-app-header topbar-glass h-14 flex items-center justify-between px-3 sm:px-6 border-b shrink-0 transition-all duration-200"
    >
      {leading}
      <div className="flex-1 min-w-0">
        <div className="relative w-full max-w-[60vw] sm:max-w-80">
          <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 text-[var(--text-muted)] pointer-events-none z-raised" size={16} />
          <input
            ref={inputRef}
            type="search"
            role="combobox"
            aria-expanded={dropdownOpen && !isOnSearch}
            aria-controls="search-results"
            aria-autocomplete="list"
            placeholder={t("media.search.placeholder")}
            aria-label={t("common.search")}
            data-testid="topbar-search-input"
            value={searchValue}
            onChange={(e) => {
              setSearchValue(e.target.value);
              if (e.target.value.trim().length > 1) setDropdownOpen(true);
            }}
            onFocus={() => {
              if (searchValue.trim().length > 1 || recents.length > 0) setDropdownOpen(true);
            }}
            onKeyDown={handleKeyDown}
            className={`w-full text-ellipsis pl-9 ${searchValue ? "pr-10" : "pr-3"} sm:pointer-fine:pr-14 py-1.5 [&::-webkit-search-cancel-button]:hidden rounded-[var(--radius-md)] bg-[var(--surface-raised)] border border-[var(--border)] text-base sm:text-sm text-[var(--text)] placeholder:text-[var(--text-muted)] focus:outline-none focus:ring-1 focus:ring-[var(--accent)]`}
          />
          {searchValue ? (
            <button
              type="button"
              onClick={() => {
                setSearchValue("");
                inputRef.current?.focus();
              }}
              className="absolute right-2.5 phone:right-0 top-1/2 -translate-y-1/2 w-5 h-5 phone:w-10 phone:h-10 rounded-full flex items-center justify-center hover:bg-[var(--surface)] transition-colors-fast cursor-pointer text-[var(--text-muted)]"
              aria-label={t("media.search.clearSearch")}
            >
              <X size={ICON.md} aria-hidden="true" />
            </button>
          ) : (
            <kbd className="absolute right-2.5 top-1/2 -translate-y-1/2 hidden sm:pointer-fine:inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded text-xs font-medium text-[var(--text-muted)] bg-[var(--surface)] border border-[var(--border)] pointer-events-none">
              {/Mac|iPhone|iPad/.test(navigator.userAgent) ? <><span className="text-xs">&#8984;</span>K</> : <><span className="text-xs">Ctrl+</span>K</>}
            </kbd>
          )}

          <SearchDropdown
            query={debouncedSearch}
            visible={dropdownOpen && !isOnSearch}
            onClose={() => setDropdownOpen(false)}
            onNavigateToSearch={navigateToSearch}
            inputRef={inputRef}
            recents={recents}
            onRemoveRecent={removeRecent}
            onClearRecents={clearRecents}
            kind={searchKind}
            onKindChange={setSearchKind}
          />
        </div>
      </div>
      <div className="flex items-center gap-3">
        <NotificationBell />
        <ProfileSwitcher profiles={profiles} activeProfileId={activeProfileId} />
      </div>
    </header>
  );
}
