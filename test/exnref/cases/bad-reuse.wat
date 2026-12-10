;; The caught reference is used again later.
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
  (func $h (param i32) (local exnref)
    local.get 1
    drop))
