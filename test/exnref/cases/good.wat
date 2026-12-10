;; The pattern Ghostscript uses: catch_all_ref, then directly throw_ref.
(module
  (tag $t (param i32))
  (func $f (param i32) (result i32)
    (local exnref)
    block (result exnref)
      try_table (catch_all_ref 0)
        local.get 0
        throw $t
      end
      i32.const 0
      return
    end
    local.set 1
    local.get 1
    throw_ref)
  (func $g (result i32)
    (local i32 exnref)
    block (result exnref)
      try_table (catch_ref $t 0)
        i32.const 1
        throw $t
      end
      i32.const 0
      return
    end
    local.set 1
    local.get 1
    throw_ref)
  (export "f" (func $f)))
