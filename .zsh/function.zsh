git-clone-bare-for-worktrees() {
    git clone $1 $2
    cd $2
    git checkout $(git commit-tree $(git hash-object -t tree /dev/null) < /dev/null)
}

# Create (or reuse) a tmux session named after the current directory.
ts() {
  # tmux session names can't contain '.' or ':'
  local name=${${PWD:t}//[.:]/_}

  if ! tmux has-session -t "=$name" 2>/dev/null; then
    # Single tmux invocation; size to the current terminal so nvim/lazygit
    # don't start at 80x24 and redraw on attach.
    tmux new-session -d -s "$name" -c "$PWD" -n code -x "${COLUMNS:-200}" -y "${LINES:-50}" \; \
      send-keys 'nvim .' C-m \; \
      new-window -n term -c "$PWD" \; \
      split-window -h -c "$PWD" \; \
      select-pane -T ai \; \
      new-window -n git -c "$PWD" \; \
      send-keys 'lg' C-m \; \
      select-window -t "$name:code"
  fi

  if [[ -n $TMUX ]]; then
    tmux switch-client -t "=$name"
  else
    tmux attach-session -t "=$name"
  fi
}

# Inside herdr: make sure the current workspace has tabs 0 nvim, 1 term, 2 git
# (lazygit), then focus 1 term. The tab you run it from becomes "0 nvim" (if it
# still has its default name) and nvim starts in it. Tabs are matched by label,
# so re-running only adds what's missing.
# prefix+0/1/2 in herdr's config.toml jump to tabs by position.
hs() {
  if [[ -z $HERDR_WORKSPACE_ID ]]; then
    print -u2 "hs: run this inside a herdr pane"
    return 1
  fi

  local ws=$HERDR_WORKSPACE_ID tabs out term_tab run_nvim_here=0
  tabs=$(herdr tab list --workspace "$ws") || return

  _hs_tab() { jq -r --arg l "$1" 'first(.result.tabs[] | select(.label == $l) | .tab_id) // empty' <<<"$tabs" }

  if [[ -z $(_hs_tab '0 nvim') ]]; then
    if jq -e --arg t "$HERDR_TAB_ID" \
        '.result.tabs[] | select(.tab_id == $t) | .label == (.number | tostring)' <<<"$tabs" >/dev/null; then
      herdr tab rename "$HERDR_TAB_ID" '0 nvim' >/dev/null
      run_nvim_here=1
    else
      out=$(herdr tab create --workspace "$ws" --cwd "$PWD" --label '0 nvim' --no-focus) || return
      herdr pane run "$(jq -r '.result.root_pane.pane_id' <<<"$out")" 'nvim .' >/dev/null
    fi
  fi

  term_tab=$(_hs_tab '1 term')
  if [[ -z $term_tab ]]; then
    out=$(herdr tab create --workspace "$ws" --cwd "$PWD" --label '1 term' --no-focus) || return
    term_tab=$(jq -r '.result.tab.tab_id' <<<"$out")
  fi

  if [[ -z $(_hs_tab '2 git') ]]; then
    out=$(herdr tab create --workspace "$ws" --cwd "$PWD" --label '2 git' --no-focus) || return
    herdr pane run "$(jq -r '.result.root_pane.pane_id' <<<"$out")" 'lazygit' >/dev/null
  fi

  unfunction _hs_tab
  herdr tab focus "$term_tab" >/dev/null

  # nvim takes over the pane hs was run from (now the background "0 nvim" tab)
  (( run_nvim_here )) && nvim .
}
