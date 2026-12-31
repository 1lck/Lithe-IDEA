// Minimal adapter for IDEA's public LSP client. The host still runs its built-in Java analysis.
package benchmark;

import com.intellij.execution.configurations.GeneralCommandLine;
import com.intellij.openapi.project.Project;
import com.intellij.openapi.vfs.VirtualFile;
import com.intellij.platform.lsp.api.LspServerSupportProvider;
import com.intellij.platform.lsp.api.ProjectWideLspServerDescriptor;
import java.nio.file.Path;
import java.util.List;
import java.util.Map;

public final class JavaServer implements LspServerSupportProvider {
    @Override
    public void fileOpened(Project project, VirtualFile file, LspServerStarter starter) {
        if ("java".equals(file.getExtension())) starter.ensureServerStarted(new Descriptor(project));
    }

    private static final class Descriptor extends ProjectWideLspServerDescriptor {
        Descriptor(Project project) {
            super(project, "Eclipse JDT LS");
        }

        @Override
        public boolean isSupportedFile(VirtualFile file) {
            return "java".equals(file.getExtension());
        }

        @Override
        public GeneralCommandLine createCommandLine() {
            String home = System.getenv("BENCH_PROFILE");
            return new GeneralCommandLine(System.getenv("BENCH_JDTLS"),
                "-data", home + "/state", "-configuration", home + "/eclipse",
                "--jvm-arg=-Xmx2G", "--jvm-arg=-Duser.home=" + home,
                "--jvm-arg=-javaagent:" + System.getenv("BENCH_LOMBOK"))
                .withEnvironment("JAVA_HOME", System.getenv("BENCH_JDK"))
                .withEnvironment("HOME", home)
                .withWorkDirectory(getProject().getBasePath());
        }

        @Override
        public Object createInitializationOptions() {
            var settings = Map.of("java", Map.of("import", Map.of("maven", Map.of("enabled", true))));
            var root = Path.of(getProject().getBasePath()).toUri().toString();
            return Map.of("workspaceFolders", List.of(root), "settings", settings);
        }
    }
}
