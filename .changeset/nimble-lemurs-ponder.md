---
type: fix
"github.com/rigsmith/rigsmith"
---

On Windows, every rigsmith tool starts git with one process instead of two. Git for Windows puts a launcher on PATH (`Git\cmd\git.exe` or `Git\bin\git.exe`) that only sets a few variables and starts the real `Git\mingw64\bin\git.exe`; the tools now start the real one directly, with the environment the launcher would have given it (`MSYSTEM` and `PLINK_PROTOCOL` when unset, and PATH led by Git's `mingw64\bin`, `usr\bin` and `%HOME%\bin`, read afresh for each call), so hooks and transports behave as before. Elsewhere, and when no launcher is on PATH, git is started as it always was. A `git` line in a script or step of your own, run through a shell, is started by that shell as before.
