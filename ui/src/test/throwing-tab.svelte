<!-- A tab that fails while it draws, as long as the test wants it to. -->
<script lang="ts">
  import { failing } from './throwing';

  if (failing.now) throw new Error(failing.message);
</script>

<p>The tab works again.</p>
