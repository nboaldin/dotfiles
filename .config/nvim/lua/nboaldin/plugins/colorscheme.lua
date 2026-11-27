-- Use the terminal's own ANSI palette (see termguicolors = false in set.lua).
-- The built-in "vim" scheme only uses cterm 0-15, so colors follow the terminal theme.
-- To go back to hex colors: set termguicolors = true and colorscheme "zephyr" below.
return {
	{
		"nboaldin/zephyr-nvim",
		name = "zephyr",
		lazy = false,
		priority = 1000,
		config = function()
			vim.o.background = "dark"
			vim.cmd.colorscheme("vim")

			-- The legacy "vim" scheme is garish (magenta popups, grey sign column,
			-- underlined cursorline). Tone it down using only ANSI colors / terminal default.
			local apply_overrides = true -- set false to see the raw "vim" scheme
			if not apply_overrides then
				return
			end
			local function hl(name, val)
				vim.api.nvim_set_hl(0, name, val)
			end
			local none = "NONE"
			hl("NormalFloat", { ctermbg = none, ctermfg = none })
			hl("FloatBorder", { ctermbg = none, ctermfg = 8 })
			hl("FloatTitle", { ctermbg = none, ctermfg = 12, cterm = { bold = true } })
			hl("Pmenu", { ctermbg = none, ctermfg = none })
			hl("PmenuSel", { ctermbg = 8, ctermfg = none })
			hl("PmenuSbar", { ctermbg = none })
			hl("PmenuThumb", { ctermbg = 8 })
			hl("SignColumn", { ctermbg = none, ctermfg = none })
			hl("FoldColumn", { ctermbg = none, ctermfg = 8 })
			hl("LineNr", { ctermfg = 8 })
			hl("CursorLineNr", { ctermfg = 11, cterm = { bold = true } })
			hl("CursorLine", { ctermbg = none, cterm = {} })
			hl("NonText", { ctermfg = 8 })
			hl("EndOfBuffer", { ctermfg = 0 }) -- palette 0 matches the terminal background, hides ~
			hl("Visual", { ctermbg = 8, ctermfg = none })
			hl("StatusLine", { ctermbg = 8, ctermfg = 15 })
			hl("StatusLineNC", { ctermbg = none, ctermfg = 8 })
			hl("WinSeparator", { ctermfg = 8 })
			hl("Directory", { ctermfg = 5 }) -- mini.files dirs link to this; normal blue, not bright cyan
			hl("ColorColumn", { ctermbg = 8 }) -- ANSI grey, follows the terminal palette (no fixed 256-color index)
		end,
	},
}
