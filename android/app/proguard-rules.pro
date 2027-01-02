# Keep kotlinx.serialization serializers
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.AnnotationsKt
-keepclassmembers class kotlinx.serialization.json.** {
    *** Companion;
}
-keepclasseswithmembers class kotlinx.serialization.json.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class org.voltr.finance.widget.data.**$$serializer { *; }
-keepclassmembers class org.voltr.finance.widget.data.** {
    *** Companion;
}
-keepclasseswithmembers class org.voltr.finance.widget.data.** {
    kotlinx.serialization.KSerializer serializer(...);
}
