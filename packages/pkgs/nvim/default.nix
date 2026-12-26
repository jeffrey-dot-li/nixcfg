{
  inputs,
  pkgs,
  lib,
  ...
}: let
  nvfetcher = builtins.mapAttrs (
    name: value:
      pkgs.vimUtils.buildVimPlugin {
        inherit name;
        inherit (value) src;
      }
  ) (pkgs.callPackages ./_sources/generated.nix {});
  min-plugins = let
    vip = pkgs.vimPlugins;
  in {
    # substitute = {
    #   package = vip.substitute-nvim;
    #   # Normally q is record macro
    #   setup = ''
    #     require('substitute').setup({})
    #     vim.keymap.set("n", "x", subst.operator, { desc = "Substitute" })
    #     vim.keymap.set("n", "xx", subst.line, { desc = "Substitute line" })
    #     vim.keymap.set("x", "x", subst.visual, { desc = "Substitute visual" })
    #   '';
    # };
    vim-visual-multi = {
      # package = nvfetcher.mc;
      package = vip.vim-visual-multi;
    };
  };

  plugins = let
    vip = pkgs.vimPlugins;
    # This can also be done with `with pkgs.vimPlugins; { ... }`
    # We don't like `with` statements it is confusing
  in {
    # https://github.com/NixOS/nixpkgs/blob/master/pkgs/applications/editors/vim/plugins/vim-plugin-names
    # Colours match the VS Code theme: Solarized Light base with the custom
    # function/variable/type colours on top (see vscode_theme.lua).
    nvim-solarized-lua = {
      package = vip.nvim-solarized-lua;
      setup = builtins.readFile ./vscode_theme.lua;
    };
    # Lean: errors, types, and the goals of the proof at the cursor in a panel.
    # The project's own Lean runs it, through elan; without one it only colours.
    lean-nvim = {
      package = vip.lean-nvim;
      setup = ''
        vim.api.nvim_create_autocmd({ "BufReadPre", "BufNewFile" }, {
          pattern = "*.lean",
          once = true,
          callback = function()
            require("lean").setup({
              mappings = true, -- under "," (:cheatsheet lean)
              infoview = {
                autoopen = function() -- A side-by-side diff has no room for it; ",i" opens it.
                  local diffview = package.loaded["diffview.lib"]
                  return vim.fn.executable("lake") == 1 and not vim.wo.diff and not (diffview and diffview.get_current_view())
                end,
              },
              lsp = { enable = vim.fn.executable("lake") == 1 },
            })
          end,
        })
      '';
    };
    # Bracket pair colours, like VS Code's editorBracketHighlight.
    rainbow-delimiters-nvim = {
      package = vip.rainbow-delimiters-nvim;
    };
    # VS Code-style project search panel: matches grouped under each file,
    # with optional find-and-replace. Uses ripgrep, so .gitignore applies.
    grug-far-nvim = {
      package = vip.grug-far-nvim;
      setup = ''
        local grug = require("grug-far")
        grug.setup({})
        vim.keymap.set("n", "<leader>fG", function() grug.open() end, { desc = "Search panel (grouped by file)" })
        vim.keymap.set("n", "<leader>fW", function()
          grug.open({ prefills = { search = vim.fn.expand("<cword>") } })
        end, { desc = "Search panel for the word under the cursor" })
        vim.keymap.set("x", "<leader>fW", function() grug.with_visual_selection() end, { desc = "Search panel for the selection" })
      '';
    };
    # Opens image files as images, drawn by the terminal. Everything else that
    # snacks does stays off.
    snacks-nvim = {
      package = vip.snacks-nvim.overrideAttrs (old: {
        # It hides an image when you leave it, and never shows it again; and its
        # "loading" text stays on top of an image that had to be converted.
        postPatch =
          (old.postPatch or "")
          + ''
            substituteInPlace lua/snacks/image/placement.lua \
              --replace-fail "  local state = self:state()
              if vim.deep_equal(state, self._state) then" "  if self.hidden and self.opts.auto_resize and #self:wins() > 0 then self.hidden = false end
              local state = self:state()
              if vim.deep_equal(state, self._state) then" \
              --replace-fail "        timer:stop()" "        timer:stop()
                    pcall(vim.api.nvim_buf_del_extmark, self.buf, ns, 999999)" \
              --replace-fail "ns, 0, 0, {
                    virt_text = {" "ns, 0, 0, {
                    id = 999999,
                    virt_text = {"
          '';
      });
      setup = ''
        -- Rex draws images the way Ghostty does, but snacks does not know its name.
        -- "ssh": send the image itself, as the app may be on another computer.
        if vim.env.TERM_PROGRAM == "rex" then
          vim.env.SNACKS_GHOSTTY = vim.env.SNACKS_GHOSTTY or "true"
          vim.env.SNACKS_SSH = vim.env.SNACKS_SSH or "true"
        end
        require("snacks").setup({
          image = {
            enabled = true,
            formats = { "png", "jpg", "jpeg", "gif", "bmp", "webp", "tiff", "heic", "avif", "icns" },
            doc = { enabled = false }, -- images inside Markdown would move the lines of a diff
          },
        })
      '';
    };
    # Animations: a trail behind the cursor and smooth scrolling. Space t a turns
    # them off until Neovim is closed, for a slow connection: a Ctrl-u is then one
    # redraw, not one for every line.
    smear-cursor-nvim = {
      package = vip.smear-cursor-nvim;
      setup = ''
        require("smear_cursor").setup({
          cursor_color = "#657b83", -- the theme's cursor (vscode_theme.lua)
          smear_between_buffers = true,
          smear_between_neighbor_lines = true,
          smear_insert_mode = true,
          max_kept_windows = 0, -- see neoscroll
        })
      '';
    };
    neoscroll-nvim = {
      package = vip.neoscroll-nvim;
      setup = ''
        local keys = { "<C-u>", "<C-d>", "<C-b>", "zt", "zz", "zb" }
        local on = true
        -- While there is any floating window, even a hidden one, each line of a
        -- smooth scroll redraws the whole screen: 700 KB for a Ctrl-u, and 55 KB
        -- without. The trail is made of them, so it pauses and keeps none.
        local options = {
          mappings = {},
          easing = "quadratic",
          duration_multiplier = 0.5,
          pre_hook = function() require("smear_cursor").enabled = false end,
          post_hook = function() require("smear_cursor").enabled = on end,
        }
        local function smooth() require("neoscroll").setup(vim.tbl_extend("force", options, { mappings = keys })) end
        smooth()
        vim.keymap.set("n", "<leader>ta", function()
          on = not on
          require("smear_cursor").enabled = on
          if on then
            smooth()
          else
            for _, key in ipairs(keys) do pcall(vim.keymap.del, { "n", "x", "s" }, key) end
          end
          vim.notify("Animations are " .. (on and "on" or "off"))
        end, { desc = "Toggle animations (smooth scrolling, cursor trail)" })
      '';
    };

    cmp-cmdline = {
      # It would load all of nvim-cmp at startup; the setup below does this part.
      package = vip.cmp-cmdline.overrideAttrs (old: {
        postPatch = (old.postPatch or "") + "rm after/plugin/cmp_cmdline.lua";
      });
      setup = ''
        -- After the first screen is up: it takes 40 ms to load.
        vim.api.nvim_create_autocmd("UIEnter", {
          once = true,
          callback = function()
            vim.defer_fn(function()
            local cmp = require("cmp")
            cmp.register_source("cmdline", require("cmp_cmdline").new())
            -- Enable completion for ':' (cmdline)
            cmp.setup.cmdline(':', {
              mapping = cmp.mapping.preset.cmdline(),
              sources = cmp.config.sources({
                { name = 'path' }    -- Hints for file paths
              }, {
                { name = 'cmdline' } -- Hints for commands (e.g., :wq, :noh)
              })
            })
            cmp.setup.cmdline('/', {
              mapping = cmp.mapping.preset.cmdline(),
              sources = {
                { name = 'buffer' } -- Hints words from the current file
              }
            })
            end, 30)
          end,
        })
      '';
    };
    nvim-ufo = {
      package = vip.nvim-ufo;
      setup = ''
        vim.o.foldcolumn = '1' -- '0' is not bad
        vim.o.foldlevel = 99 -- Using ufo provider need a large value, feel free to decrease the value
        vim.o.foldlevelstart = 99
        vim.o.foldenable = true


        -- Using ufo provider need remap `zR` and `zM`. If Neovim is 0.6.1, remap yourself
        vim.keymap.set('n', 'zR', require('ufo').openAllFolds, { desc = 'Unfold everything' })
        -- zM: Close All but keep Top Level (Level 1)
        vim.keymap.set('n', 'zM', function()
            require('ufo').closeFoldsWith(1)
        end, { desc = 'Fold everything but the top level' })

        -- K: Peek Fold (or hover if not folded)
        vim.keymap.set('n', 'K', function()
            local winid = require('ufo').peekFoldedLinesUnderCursor()
            if not winid then
                vim.lsp.buf.hover()
            end
        end, { desc = 'Show type and docs (hover), or peek into a fold' })
        -- 3. Setup UFO
        require('ufo').setup({
            provider_selector = function(bufnr, filetype, buftype)
                return { 'treesitter', 'indent' }
            end
        })--
      '';
    };
    auto-session = {
      package = vip.auto-session;
      setup = ''
        require("auto-session").setup({
          -- Never save the Neo-tree sidebar into a session: restoring its
          -- buffer clashes with Neo-tree opening its own on `nvim .`
          -- ("E95: Buffer with this name already exists", neo-tree #1365,
          -- open until Neo-tree v4). "checkhealth" is auto-session's default.
          close_filetypes_on_save = { "checkhealth", "neo-tree" },
        })
      '';
    };
    alpha-nvim = {
      package = vip.alpha-nvim;
      setup = ''
        local alpha = require("alpha")
        local dashboard = require("alpha.themes.dashboard")
        dashboard.section.header.val = {
        [[⠀⠀⠀⠀⠀⠀⢀⡤⣤⣀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⣀⡀⠀⠀⠀⠀⠀⠀]],
        [[⠀⠀⠀⠀⠀⢀⡏⠀⠀⠈⠳⣄⠀⠀⠀⠀⠀⣀⠴⠋⠉⠉⡆⠀⠀⠀⠀⠀]],
        [[⠀⠀⠀⠀⠀⢸⠀⠀⠀⠀⠀⠈⠉⠉⠙⠓⠚⠁⠀⠀⠀⠀⣿⠀⠀⠀⠀⠀]],
        [[⠀⠀⠀⠀⢀⠞⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠀⠹⣄⠀⠀⠀⠀]],
        [[⠀⠀⠀⠀⡞⠀⠀⠀⠀⠀⠶⠀⠀⠀⠀⠀⠀⠦⠀⠀⠀⠀⠀⠸⡆⠀⠀⠀]],
        [[⢠⣤⣶⣾⣧⣤⣤⣀⡀⠀⠀⠀⠀⠈⠀⠀⠀⢀⡤⠴⠶⠤⢤⡀⣧⣀⣀⠀]],
        [[⠻⠶⣾⠁⠀⠀⠀⠀⠙⣆⠀⠀⠀⠀⠀⠀⣰⠋⠀⠀⠀⠀⠀⢹⣿⣭⣽⠇]],
        [[⠀⠀⠙⠤⠴⢤⡤⠤⠤⠋⠉⠉⠉⠉⠉⠉⠉⠳⠖⠦⠤⠶⠦⠞⠁⠀⠀ ]],
        }
        dashboard.section.header.opts.hl = "Keyword"
        dashboard.section.buttons.val = {
        dashboard.button("e", "  New file", ":ene <BAR> startinsert <CR>"),
        dashboard.button("nf", "  Note Files", ":NoteFiles <CR>"),
        dashboard.button("ng", "  Search Notes", ":NoteText <CR>"),
        dashboard.button("c", "  Calendar", ":Calendar <CR>"),
        dashboard.button("f", "  Find file", ":Telescope find_files <CR>"),
        dashboard.button("g", "󰺄  Live grep", ":Telescope live_grep <CR>"),
        dashboard.button("q", "󰅚  Quit NVIM", ":qa<CR>"),
        }

        dashboard.section.footer.val = "meoww :3"
        dashboard.section.footer.opts.hl = "Keyword"

        dashboard.config.opts.noautocmd = true

        vim.cmd([[autocmd User AlphaReady set showtabline=0 | autocmd BufUnload <buffer> set showtabline=2]])

        alpha.setup(dashboard.config)
      '';
    };
  };

  customRC = "vim.cmd('source ${./init.vim}')" + builtins.readFile ./min_init.lua + builtins.readFile ./init.lua;
  min-init = builtins.readFile ./min_init.lua;

  nvfMinConfig = {
    config.vim = {
      globals.mapleader = " ";
      luaConfigRC.custom = min-init;
      extraPlugins = min-plugins;
      viAlias = lib.mkDefault true;
      vimAlias = lib.mkDefault false;

      mini = {
        ai.enable = true;
      };
      languages = {
        enableDAP = true;
        enableExtraDiagnostics = true;
        enableFormat = true;
        enableTreesitter = true;
        bash.enable = true;
        clang = {
          enable = true;
          cHeader = true;
        };
        markdown = {
          enable = true;
          format.type = ["prettier"]; # nvf's default is deno, which is being wound down.
        };
        nix = {
          enable = true;
        };
        rust = {
          enable = true;
          extensions.crates-nvim.enable = true;
        };
        python = {
          enable = true;
        };
        go = {
          enable = true;
          dap.enable = false;
          extraDiagnostics.enable = false;
        };
        typescript = {
          enable = true;
          format.enable = false;
          extraDiagnostics.enable = false;
        };
        tsx.enable = true;
      };

      treesitter = {
        # Highlighting only, for what turns up in reviews. Without a parser
        # Neovim falls back to its much cruder regex highlighting.
        grammars = with pkgs.vimPlugins.nvim-treesitter.grammarPlugins; [
          css
          diff
          dockerfile
          fish
          git_config
          gitcommit
          gomod
          gosum
          hcl
          helm
          html
          ini
          javascript
          jq
          json
          make
          proto
          sql
          starlark
          terraform
          toml
          xml
          yaml
        ];
        enable = true;
        fold = true;
        context.enable = true;
        # technically shouldn't enable highlight in minimal but whatever
        highlight.enable = true;
        indent.enable = true;
        addDefaultGrammars = false; # cuz its broken rn
      };
      lsp = {
        enable = true;
        formatOnSave = true;
        lightbulb.enable = true;
        lspSignature.enable = true;
        lspconfig.enable = true;
        mappings = {
          addWorkspaceFolder = "<leader>wa";
          codeAction = "<leader>a";
          format = "<C-f>";
          goToDeclaration = "gD";
          goToDefinition = "gd";
          hover = "K";
          listImplementations = "gi";
          listReferences = "gr";
          listWorkspaceFolders = "<leader>wl";
          nextDiagnostic = "<leader>j";
          previousDiagnostic = "<leader>k";
          openDiagnosticFloat = "<leader>e";
          removeWorkspaceFolder = "<leader>wr";
          renameSymbol = "<leader>r";
          signatureHelp = "<C-k>";
        };
      };
      utility = {
        surround.enable = true;
        motion = {
          flash-nvim.enable = true;
          hop.enable = false;
          leap.enable = false;
          # Shows the vim ewE W on the line
          precognition.enable = true;
        };
      };
    };
  };

  nvfConfig = {
    config.vim = {
      extraPackages = [pkgs.imagemagick]; # converts the image formats that terminals don't take

      luaConfigRC.custom = customRC;
      luaConfigRC.reviewMode = builtins.readFile ./review_mode.lua;
      luaConfigRC.beside = builtins.readFile ./beside.lua;
      luaConfigRC.even_panels = builtins.readFile ./even_panels.lua;
      luaConfigRC.diff_wheel = builtins.readFile ./diff_wheel.lua;
      additionalRuntimePaths = [./runtime]; # queries: read when a file of the language opens
      options.wrap = false; # Space t w wraps a file's long lines.
      luaConfigRC.palette = builtins.readFile ./palette.lua;
      luaConfigRC.lean_colours = builtins.readFile ./lean_colours.lua;
      luaConfigRC.cheatsheet = builtins.replaceStrings ["@cheatsheet@"] ["${pkgs.writeTextDir "CHEATSHEET.md" (builtins.readFile ./CHEATSHEET.md)}/CHEATSHEET.md"] (builtins.readFile ./cheatsheet.lua);
      # nvf allows 500 ms, which Prettier nearly needs for a long file on a VM.
      # Saving waits only as long as formatting takes.
      formatter.conform-nvim.setupOpts.format_on_save = lib.mkForce (lib.generators.mkLuaInline ''
        function()
          if vim.b.nvf_format_save == false or (vim.b.nvf_format_save == nil and not vim.g.nvf_format_save) then return end
          return { lsp_format = "fallback", timeout_ms = 3000 }
        end
      '');
      # Saving formats Markdown only where there is a Prettier config: elsewhere
      # it would rewrite the whole file around a small edit. Ctrl-f always does.
      luaConfigRC.markdown_format_on_save = ''
        vim.api.nvim_create_autocmd("FileType", {
          group = vim.api.nvim_create_augroup("nixcfg_markdown_format", { clear = true }),
          pattern = "markdown",
          callback = function(args)
            local asked = vim.fs.root(args.buf, function(name)
              return vim.startswith(name, ".prettierrc") or vim.startswith(name, "prettier.config.")
            end)
            if not asked then vim.b[args.buf].nvf_format_save = false end
          end,
        })
      '';
      # Ctrl-l in the box where you type a tree search (or a new name).
      luaConfigRC.tree_prompt_clear = ''
        vim.api.nvim_create_autocmd("FileType", {
          group = vim.api.nvim_create_augroup("nixcfg_tree_prompt", { clear = true }),
          pattern = "neo-tree-popup",
          callback = function(args) vim.keymap.set("i", "<C-l>", "<End><C-u>", { buffer = args.buf, desc = "Clear" }) end,
        })
      '';
      # The Rust server needs cargo and rustc, and opening a Rust file fails without
      # them. A project's own (devenv, rustup) are used if they work there: rustup
      # without a default toolchain has a cargo that only prints an error.
      luaConfigRC.rust_toolchain = ''
        vim.api.nvim_create_autocmd({ "BufReadPre", "BufNewFile" }, {
          group = vim.api.nvim_create_augroup("nixcfg_rust_toolchain", { clear = true }),
          pattern = "*.rs",
          callback = function(args)
            local dir = vim.fs.dirname(vim.api.nvim_buf_get_name(args.buf))
            local opts = { cwd = vim.fn.isdirectory(dir) == 1 and dir or nil, env = { RUSTUP_AUTO_INSTALL = "0" }, timeout = 5000 }
            local function works(program)
              local ok, process = pcall(vim.system, { program, "--version" }, opts)
              return ok and process:wait().code == 0
            end
            if not (works("cargo") and works("rustc")) then
              vim.env.PATH = "${lib.makeBinPath [pkgs.cargo pkgs.rustc]}:" .. vim.env.PATH
              vim.env.RUST_SRC_PATH = vim.env.RUST_SRC_PATH or "${pkgs.rustPlatform.rustLibSrc}"
            end
            return true -- Once is enough.
          end,
        })
      '';
      # Clipboard: on a Mac outside SSH, leave vim.g.clipboard unset so Neovim
      # uses pbcopy/pbpaste. Elsewhere copy with OSC 52. Reading the clipboard
      # with OSC 52 makes Neovim wait for the terminal's reply, and terminals
      # that never answer (Rex, and probably VS Code's) block Neovim for the full
      # timeout, e.g. on <leader>y (SwapRegisters reads +). So query only
      # terminals known to answer; otherwise paste returns what Neovim last copied.
      # lazygit runs in a toggleterm float, which only starts in terminal mode
      # when it opens. Re-entering the float (after Ctrl-Esc or a window switch)
      # left it in normal mode, where Neovim takes keys such as Tab (<C-i>,
      # jump forward) instead of lazygit. The terminal-mode <leader> mappings
      # (Space t t, Space y s) also made Neovim hold every Space, lazygit's
      # stage key, waiting for a mapping. In lazygit's buffer: always terminal
      # mode when entered, and Space goes straight through.
      luaConfigRC.lazygitKeys = ''
        vim.api.nvim_create_autocmd({ "TermOpen", "BufEnter" }, {
          pattern = "term://*lazygit*",
          callback = function(args)
            if not vim.b[args.buf].lazygit_keys then
              vim.b[args.buf].lazygit_keys = true
              vim.keymap.set("t", "<Space>", "<Space>", { buffer = args.buf, nowait = true, desc = "Space to lazygit" })
            end
            if vim.api.nvim_get_current_buf() == args.buf then vim.cmd("startinsert") end
          end,
        })
      '';

      luaConfigRC.osc52 = ''
        local local_mac = vim.fn.has("mac") == 1 and vim.env.SSH_TTY == nil and vim.env.SSH_CONNECTION == nil
        if not local_mac then
          local osc52 = require("vim.ui.clipboard.osc52")
          local answers_reads = ({ ["xterm-kitty"] = true, ["xterm-ghostty"] = true, wezterm = true })[vim.env.TERM or ""]
          local last = {}
          local function copy(reg)
            local send = osc52.copy(reg)
            return function(lines, regtype)
              last[reg] = { lines, regtype }
              send(lines, regtype)
            end
          end
          local function paste(reg)
            if answers_reads then
              return osc52.paste(reg)
            end
            return function()
              return last[reg] or { {}, "v" }
            end
          end
          vim.g.clipboard = {
            name = answers_reads and "OSC 52" or "OSC 52 (copy only)",
            copy = { ["+"] = copy("+"), ["*"] = copy("*") },
            paste = { ["+"] = paste("+"), ["*"] = paste("*") },
          }
        end
      '';
      extraPlugins = plugins;
      # package = inputs.neovim-overlay.packages.${pkgs.system}.neovim;
      viAlias = false;
      vimAlias = true;
      enableLuaLoader = true;
      preventJunkFiles = true;
      # tabWidth = 4;
      clipboard = {
        # enable = true;
        # Use system register for clipboard
        # registers = "unnamedplus";
        # Don't use this, instead, to copy in vim, use "+y
      };
      options = {
        mouse = "a";
        cmdheight = 1;
        scrolloff = 6;
        autoindent = true;

        # Can see function signatures
        # We also override zM to fold to 1
        # foldlevel = 1;
        # foldlevelstart = 1;
        foldlevel = 99;
      };

      utility = {
        ccc.enable = false;
        vim-wakatime.enable = false;
        diffview-nvim.enable = true;
        yanky-nvim.enable = false;
      };

      telescope = {
        enable = true;
        # Every vim.ui.select choice (code actions, review prompts) as a list.
        extensions = [
          {
            name = "ui-select";
            packages = [pkgs.vimPlugins.telescope-ui-select-nvim];
          }
        ];
        # nvf's default passes --no-ignore, so live grep searched files that
        # .gitignore excludes (build outputs, venvs, data). Same arguments
        # without it; --hidden keeps dotfiles such as .github/ searchable, and
        # .git/ itself stays out. mkForce: a plain list would be appended.
        setupOpts.defaults.vimgrep_arguments = lib.mkForce [
          "${pkgs.ripgrep}/bin/rg"
          "--color=never"
          "--no-heading"
          "--with-filename"
          "--line-number"
          "--column"
          "--smart-case"
          "--hidden"
          "--glob=!**/.git/*"
        ];
        # Ctrl-l clears what you typed, as it clears a search everywhere else.
        setupOpts.defaults.mappings = lib.genAttrs ["i" "n"] (_: {
          "<C-l>" = lib.generators.mkLuaInline ''
            function(buf) require("telescope.actions.state").get_current_picker(buf):reset_prompt() end
          '';
        });
        # List files in the order of the tree on the left: at each level folders
        # first, then files. \1 and \2 stand in for the slashes while sorting.
        setupOpts.pickers.find_files.find_command = lib.mkForce [
          "${pkgs.writeShellScript "files-in-tree-order" ''
            export LC_ALL=C
            ${pkgs.fd}/bin/fd --type=file "$@" |
              ${pkgs.gnused}/bin/sed 's|^|/|; s|/\([^/]*\)$|\x02\1|; s|/|\x01|g' |
              ${pkgs.coreutils}/bin/sort |
              ${pkgs.gnused}/bin/sed 's|[\x01\x02]|/|g; s|^/||'
          ''}"
        ];
        setupOpts.defaults.file_ignore_patterns = [
          "node_modules"
          ".git/"
          "dist/"
          "build/"
          "target/"
          "result/"
          "_sources/"
          "*.lock"
        ];
      };
      autopairs.nvim-autopairs.enable = true;

      notes = {
        todo-comments.enable = true;
      };

      theme = {
        enable = false;
      };

      maps = {
        normal = {
          # Can bind something to this if it makes sense
          # "<leader>\\" = {
          #   action = "<CMD>Telescope find_files<CR>";
          # };
          # Close the file and keep the split; asks if there are unsaved changes.
          "<leader>bd" = {
            action = "<cmd>Bdelete<cr>";
            desc = "Close this file";
          };
          "<leader>fp" = {
            action = "<CMD>Telescope buffers<CR>";
            desc = "Switch between open files (buffers)";
          };
          "<leader>fo" = {
            action = "<CMD>Telescope current_buffer_fuzzy_find<CR>";
            desc = "Search in this file";
          };
          # "<leader>f" = {
          #   action = "<CMD>Telescope live_grep<CR>";
          # };

          # For this file only: wrapping suits prose, not code or wide tables.
          "<leader>tw" = {
            action = "<cmd>setlocal wrap!<cr>";
            desc = "Toggle line wrapping";
          };

          "<leader>tt" = {
            action = "<CMD>ToggleTerm<CR>";
            desc = "Toggle terminal";
          };
          # Enter insert by default when toggling terminal
          "<leader>t1" = {
            action = "<CMD>ToggleTermSingle 1 true<CR>";
            desc = "Toggle terminal";
          };
          "<leader>t2" = {
            action = "<CMD>ToggleTermSingle 2 true<CR>";
            desc = "Toggle terminal";
          };
          "<leader>t3" = {
            action = "<CMD>ToggleTermSingle 3 true<CR>";
            desc = "Toggle terminal";
          };
          "<leader>t4" = {
            action = "<CMD>ToggleTermSingle 4 true<CR>";
            desc = "Toggle terminal";
          };

          # Leader k /j which are go to prev / next diagnostic
          # TODO: Figure out how to open hover / peek def

          # Navigation override
          # "<C-u>" = {
          #   action = "<C-u>zz";
          #   desc = "Half page up + recenter";
          # };
          # "<C-d>" = {
          #   action = "<C-d>zz";
          #   desc = "Half page down + recenter";
          # };
          # "<C-f>" = {
          #   action = "<C-f>zz";
          #   desc = "Full page up + recenter";
          # };
          # "<C-b>" = {
          #   action = "<C-b>zz";
          #   desc = "Full page down + recenter";
          # };

          # Swap registers
          "<leader>y" = {
            action = "<cmd>SwapRegisters<cr>";
            desc = "Swap \" and + registers";
          };

          #           # Fold
          #           "zM" = {
          #             action = "function()
          #   vim.wo.foldlevel = 1
          # end";
          #             lua = true;
          #             desc = "Close to top level fold";
          #           };
        };
        # Command line mode
        command = {
          "<M-Left>" = {
            action = "<S-Left>";
            desc = "Move back a word";
          };
          "<M-Right>" = {
            action = "<S-Right>";
            desc = "Move forward a word";
          };
          "<M-BS>" = {
            action = "<C-w>";
            desc = "Delete a word";
          };
        };

        terminal = {
          # <C-\\> toggles terminal in nvim
          # get out of terminal mode in toggleterm
          "<leader>ys" = {
            action = "<cmd>SwapRegisters<cr>";
            desc = "Swap \" and + registers";
          };
          "<leader>tt" = {
            action = "<CMD>ToggleTerm<CR>";
            desc = "Toggle terminal";
          };
          "<leader>t1" = {
            action = "<CMD>ToggleTermSingle 1 <CR>";
            desc = "Toggle terminal";
          };
          "<leader>t2" = {
            action = "<CMD>ToggleTermSingle 2 <CR>";
            desc = "Toggle terminal";
          };
          "<leader>t3" = {
            action = "<CMD>ToggleTermSingle 3 <CR>";
            desc = "Toggle terminal";
          };
          "<leader>t4" = {
            action = "<CMD>ToggleTermSingle 4 <CR>";
            desc = "Toggle terminal";
          };
          "<C-Esc>" = {
            action = "<C-\\><C-n>";
            silent = true;
          };
        };
      };

      # assistant = {
      #   supermaven-nvim = {
      #     enable = true;
      #     setupOpts.keymaps = {
      #       accept-suggestion = "<C-j>";
      #     };
      #   };
      # };

      # Asking git for ignored files the "traditional" way makes it walk through
      # all of them (0.6 s in a repository with a big .venv or .tools), and Neovim
      # waits. "matching" stops at an ignored folder.
      pluginOverrides.neo-tree-nvim = pkgs.vimPlugins.neo-tree-nvim.overrideAttrs (old: {
        pname = "neo-tree-nvim"; # The name nvf loads it by.
        name = "neo-tree-nvim";
        postPatch =
          (old.postPatch or "")
          + ''
            substituteInPlace lua/neo-tree/git/init.lua \
              --replace-fail 'opts.ignored or "traditional"' 'opts.ignored or "matching"'
          '';
      });
      filetree.neo-tree = {
        enable = true;
        setupOpts.git_status_async = true; # nvf's default is to wait for git.
        # Not auto_clean_after_session_restore: it closes a restored tree
        # window, and when that is the session's only window the restore fails
        # with "E444: Cannot close last window". auto-session's
        # close_filetypes_on_save already keeps the tree out of saved sessions.

        # Space is the leader in the tree too; Enter opens and closes folders.
        setupOpts.window.mappings."<space>" = "none";

        # Ctrl-l clears the search everywhere (docs/keybindings.md). A search in
        # the tree is a filter, which Neovim's own Ctrl-l leaves alone.
        setupOpts.filesystem.window.mappings."<C-l>" = lib.generators.mkLuaInline ''
          {
            function(state)
              vim.cmd("nohlsearch")
              if state.search_pattern then require("neo-tree.sources.filesystem").reset_search(state, true) end
            end,
            desc = "clear_filter",
          }
        '';
        # In the changed files, gg goes to the top as everywhere else, not commit
        # and push. Committing and pushing is lazygit's (Space g g).
        setupOpts.git_status.window.mappings =
          lib.genAttrs ["gg" "gc" "gp" "gl" "gU"] (_: "none")
          // {
            "gr" = lib.generators.mkLuaInline ''
              {
                function(state)
                  local node = state.tree:get_node()
                  if not node or node.type == "message" then return end
                  local path = node:get_id()
                  local dir = node.type == "directory" and path or vim.fs.dirname(path)
                  local function git(...) return vim.system({ "git", "-C", dir, ... }, { text = true }):wait() end
                  if git("ls-tree", "--name-only", "HEAD", "--", path).stdout == "" then
                    vim.notify(node.name .. " is new, so there is no older version to go back to. d deletes it.", vim.log.levels.WARN)
                    return
                  end
                  require("neo-tree.ui.inputs").confirm("Discard all changes to " .. node.name .. "?", function(yes)
                    if not yes then return end
                    local result = git("checkout", "HEAD", "--", path)
                    if result.code ~= 0 then vim.notify(result.stderr, vim.log.levels.ERROR) end
                    vim.cmd("silent! checktime") -- show it in files that are open
                    require("neo-tree.events").fire_event("git_event")
                  end)
                end,
                desc = "discard_changes",
              }
            '';
          };
        # fd ignores case only while the search has no capital letter.
        setupOpts.filesystem.find_args = {
          fd = ["--ignore-case"];
          fdfind = ["--ignore-case"];
        };
      };

      statusline.lualine = {
        enable = true;
        theme = "auto";
      };
      minimap = {
        minimap-vim.enable = false;
      };

      autocomplete = {
        nvim-cmp = {
          enable = true;
          # https://github.com/NotAShelf/nvf/blob/4b95ae106c832bea347ad2bd53f2c40d880f0d27/modules/plugins/completion/nvim-cmp/nvim-cmp.nix#L64
          # mappings = {};
          sourcePlugins = [
            # "supermaven-nvim"
            "telescope"
            "nvim-treesitter"
          ];
        };
        blink-cmp = {
          # enable = true;
        };
      };

      ui = {
        noice.enable = true;
        # Space t m: the message you just missed is at the top.
        noice.setupOpts.commands.history = {
          view = "split";
          opts = {
            enter = true;
            format = "details";
            size = "40%";
          };
          filter_opts.reverse = true;
        };
      };

      # visuals = {
      #   enable = true;
      #   indentBlankline = {
      #     enable = true;
      #     #          eolChar = null;
      #     #fillChar = null;
      #   };
      #   highlight-undo.enable = true;
      # };

      notify = {
        nvim-notify.enable = true;
      };

      terminal.toggleterm = {
        enable = true;
        setupOpts = {
          direction = "horizontal";
          winbar.enabled = true;
          enable_winbar = true;
        };
        mappings.open = "<C-\\>";
        lazygit = {
          enable = true;
        };
      };

      git = {
        enable = true;
        gitsigns = {
          enable = true;
        };
      };
      tabline = {
        nvimBufferline = {
          enable = true;
          setupOpts.options = {
            numbers = "none";
            sort_by = "insert_at_end"; # The order you opened them in.
            indicator.style = "none"; # The background shows which one is open.
            show_close_icon = false; # At the far right: it closes a tab page.
          };
          # The plugin's own colours are a darker shade of the background. These
          # are the sidebar's, with the open file in the editor's.
          setupOpts.highlights = lib.generators.mkLuaInline ''
            (function()
              local bar, open, border = "#eee8d5", "#fdf6e3", "#ddd6c1"
              local text, faint = "#586e75", "#7b8a8c"
              local hl = {
                fill = { bg = bar },
                trunc_marker = { fg = text, bg = bar },
                offset_separator = { fg = border, bg = bar },
              }
              -- A file that is not shown, one shown in another split, the open one.
              for suffix, c in pairs({ [""] = { text, bar }, _visible = { text, bar }, _selected = { "#333333", open } }) do
                for _, part in ipairs({ "buffer", "close_button", "diagnostic", "duplicate", "numbers" }) do
                  local name = part == "buffer" and suffix == "" and "background" or part .. suffix
                  hl[name] = { fg = part == "duplicate" and faint or c[1], bg = c[2], bold = false, italic = false }
                end
                for part, fg in pairs({ error = "#dc322f", warning = "#9f7800", info = c[1], hint = c[1] }) do
                  hl[part .. suffix] = { fg = fg, bg = c[2], bold = false, italic = false }
                  hl[part .. "_diagnostic" .. suffix] = { fg = fg, bg = c[2], bold = false, italic = false }
                end
                hl["modified" .. suffix] = { fg = "#cb4b16", bg = c[2] }
                hl["separator" .. suffix] = { fg = border, bg = c[2] }
                hl["pick" .. suffix] = { fg = "#dc322f", bg = c[2], bold = true, italic = false }
              end
              hl.tab = { fg = text, bg = bar }
              hl.tab_selected = { fg = "#333333", bg = open }
              hl.tab_separator = { fg = border, bg = bar }
              hl.tab_separator_selected = { fg = border, bg = open }
              return hl
            end)()
          '';
        };
      };
      binds = {
        whichKey.enable = true;
      };
    };
  };
  customNeovim = inputs.nvf.lib.neovimConfiguration {
    modules = [nvfMinConfig nvfConfig];
    inherit pkgs;
  };
  neovimMin = inputs.nvf.lib.neovimConfiguration {
    modules = [nvfMinConfig];
    inherit pkgs;
  };
in {
  nvim = customNeovim.neovim;
  nvim-min = neovimMin.neovim;
}
