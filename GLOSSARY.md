# Glossary

**You**: the GitHub login `gh` is signed in as. The same login on another machine or worktree is still you.

**PR owner**: the author of a layer's pull request on GitHub. A bot that opened the PR is its owner. Commits others push to the PR don't change its owner.

**Out of sync**: GitHub's copy of the stack has changes you haven't pulled: a layer moved on GitHub (a teammate's push, an upstack rebase, GitHub restacking after a merge) or a layer exists on GitHub that you don't have locally.

**Shape**: which layers a stack has, and in which order. GitHub's shape **extends** yours when it is your layers in the same order with more on top; otherwise, if they aren't equal, the **shapes differ**. Layers you added locally and haven't submitted yet don't count against the comparison.
