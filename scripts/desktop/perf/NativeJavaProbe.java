// Read-only observer in an isolated IDEA profile. Run separately from resource sampling.
package benchmark;

import com.google.gson.Gson;
import com.intellij.codeInsight.documentation.DocumentationManager;
import com.intellij.openapi.diagnostic.Logger;
import com.intellij.openapi.fileEditor.FileDocumentManager;
import com.intellij.openapi.progress.ProcessCanceledException;
import com.intellij.openapi.project.DumbAware;
import com.intellij.openapi.project.DumbService;
import com.intellij.openapi.project.Project;
import com.intellij.openapi.roots.ProjectRootManager;
import com.intellij.openapi.startup.ProjectActivity;
import com.intellij.openapi.vfs.LocalFileSystem;
import com.intellij.psi.PsiElement;
import com.intellij.psi.PsiManager;
import com.intellij.psi.PsiReference;
import com.intellij.psi.search.GlobalSearchScope;
import com.intellij.psi.search.searches.ReferencesSearch;
import com.intellij.util.concurrency.AppExecutorUtil;
import kotlin.Unit;
import kotlin.coroutines.Continuation;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.TimeUnit;

public final class NativeJavaProbe implements ProjectActivity, DumbAware {
    private record Sample(long timestamp, double definitionMs, String target,
                          double referencesMs, List<String> sites, double documentationMs, boolean documented) {}

    private final List<Sample> attempts = new ArrayList<>();
    private final List<Sample> rounds = new ArrayList<>();
    private long firstDefinition;
    private long firstCompleteSearch;
    private int cancelled;
    private String sdk;
    private String error;

    @Override
    public Object execute(Project project, Continuation<? super Unit> continuation) {
        AppExecutorUtil.getAppScheduledExecutorService().execute(() -> sample(project));
        return Unit.INSTANCE;
    }

    private void sample(Project project) {
        if (project.isDisposed()) return;
        try {
            DumbService.getInstance(project).runReadActionInSmartMode(() -> measure(project));
        } catch (ProcessCanceledException e) {
            // Index updates may cancel a smart read while Maven is importing the project.
            cancelled++;
        } catch (RuntimeException e) {
            error = e.getClass().getSimpleName();
            Logger.getInstance(NativeJavaProbe.class).warn(e);
        }
        try {
            Path file = Path.of(System.getenv("BENCH_RESULT"));
            Path temp = file.resolveSibling("partial.json");
            Files.writeString(temp, new Gson().toJson(this));
            Files.move(temp, file, StandardCopyOption.ATOMIC_MOVE);
            if (error == null && rounds.size() < 5) {
                AppExecutorUtil.getAppScheduledExecutorService().schedule(() -> sample(project), 2, TimeUnit.SECONDS);
            }
        } catch (IOException e) {
            Logger.getInstance(NativeJavaProbe.class).warn(e);
        }
    }

    private void measure(Project project) {
        var root = Path.of(project.getBasePath());
        var sdkInfo = ProjectRootManager.getInstance(project).getProjectSdk();
        if (sdkInfo == null) return;
        sdk = sdkInfo.getName();
        var source = LocalFileSystem.getInstance().findFileByNioFile(root.resolve(System.getenv("BENCH_SOURCE")));
        if (source == null) return;
        var file = PsiManager.getInstance(project).findFile(source);
        if (file == null) return;
        String method = "checkInstanceIsLegal";
        int offset = file.getText().indexOf(method);
        if (offset < 0) throw new IllegalStateException("Nacos source changed");
        long start = System.nanoTime();
        PsiReference reference = file.findReferenceAt(offset + 2);
        PsiElement target = reference == null ? null : reference.resolve();
        double definitionMs = elapsed(start);
        long timestamp = System.currentTimeMillis();
        String location = target == null ? "" : location(root, target);
        boolean resolved = location.equals("api/src/main/java/com/alibaba/nacos/api/naming/utils/NamingUtils.java:173");
        if (!resolved || firstDefinition == 0) {
            attempts.add(new Sample(timestamp, definitionMs, location, 0, List.of(), 0, false));
            if (resolved) firstDefinition = timestamp;
            return;
        }
        start = System.nanoTime();
        var references = ReferencesSearch.search(target, GlobalSearchScope.projectScope(project)).findAll();
        double referencesMs = elapsed(start);
        long searchCompleted = System.currentTimeMillis();
        var sites = references.stream().map(r -> location(root, r.getElement())).sorted().toList();
        if (firstCompleteSearch == 0 && sites.size() != 13) {
            attempts.add(new Sample(timestamp, definitionMs, location, referencesMs, sites, 0, false));
            return;
        }
        start = System.nanoTime();
        var original = reference.getElement();
        var doc = DocumentationManager.getProviderFromElement(target, original).generateDoc(target, original);
        double docMs = elapsed(start);
        if (firstCompleteSearch == 0) firstCompleteSearch = searchCompleted;
        rounds.add(new Sample(timestamp, definitionMs, location, referencesMs, sites, docMs, doc != null && doc.contains(method)));
    }

    private static String location(Path root, PsiElement element) {
        var file = element.getContainingFile().getVirtualFile();
        var doc = FileDocumentManager.getInstance().getDocument(file);
        return root.relativize(file.toNioPath()) + ":" + (doc.getLineNumber(element.getTextOffset()) + 1);
    }

    private static double elapsed(long start) {
        return (System.nanoTime() - start) / 1_000_000.0;
    }
}
