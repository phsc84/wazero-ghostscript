;; Throws another exception before the rethrow (the wazero#2522 trigger).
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
    i32.const 2
    throw $t))
