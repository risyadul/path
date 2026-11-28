package com.risyadul.path;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;

import com.risyadul.path.internal.KillSwitch;
import java.util.HashMap;
import java.util.Map;
import org.junit.Test;
import org.junit.runner.RunWith;
import org.robolectric.RobolectricTestRunner;
import org.robolectric.RuntimeEnvironment;

/**
 * Java callers can pass null anywhere. Kotlin's parameter null checks would otherwise throw a
 * NullPointerException into the app before the SDK's kill-switch guard runs. This class never
 * initializes the SDK with a valid config; {@link PathApiTest} owns the process-wide instance.
 */
@RunWith(RobolectricTestRunner.class)
public class PathJavaInteropTest {
    @Test
    public void everyPublicMethodAcceptsNull() {
        Map<String, Object> nullKeyAndValue = new HashMap<>();
        nullKeyAndValue.put(null, "value");
        nullKeyAndValue.put("key", null);

        Path.init(null, null);
        Path.init(RuntimeEnvironment.getApplication(), null);
        Path.init(null, new PathConfig("wk", "https://path.example.com"));
        Path.init(RuntimeEnvironment.getApplication(), new PathConfig(null, null));
        Path.track(null);
        Path.track(null, null);
        Path.track("Event", null);
        Path.track("Event", nullKeyAndValue);
        Path.screen(null);
        Path.screen(null, null);
        Path.screen("Home", nullKeyAndValue);
        Path.identify(null);
        Path.identify(null, null);
        Path.identify("user", nullKeyAndValue);
        Path.alias(null);
        Path.alias(null, null);
        Path.alias("user", null);
        Path.register(null);
        Path.register(nullKeyAndValue);
        Path.unregister(null);
        Path.reset();
        Path.optIn();
        Path.optOut();
        Path.flush();
        Path.setDebugLogging(false);

        assertFalse(KillSwitch.INSTANCE.isTripped());
    }

    @Test
    public void aConfigBuiltFromNullsHasEmptyValues() {
        PathConfig config = new PathConfig(null, null, true);
        assertEquals("", config.getWriteKey());
        assertEquals("", config.getEndpoint());
    }
}
